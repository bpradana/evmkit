package evmkit

import (
	"context"
	"errors"
	"iter"
	"math"
	"math/big"
	"slices"
	"strings"
	"time"

	ethereum "github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/event"
	gethrpc "github.com/ethereum/go-ethereum/rpc"
)

// Cursor marks the last processed log. Resume verifies the cursor's block hash
// when the cursor's height is scanned again.
type Cursor struct {
	Block uint64
	Index uint
	Hash  common.Hash
}

// Log embeds a go-ethereum event and supports resumption.
type Log struct {
	types.Log
}

// Cursor returns a checkpoint for this event.
func (l Log) Cursor() Cursor {
	return Cursor{
		l.BlockNumber,
		l.Index,
		l.BlockHash,
	}
}

// LogStream queries historical or live logs. Builders return modified copies.
type LogStream struct {
	c           *Client
	ctx         context.Context
	q           ethereum.FilterQuery
	from        *uint64
	cursor      *Cursor
	unconfirmed bool
}

// Events starts a log stream for a query.
func (c *Client) Events(ctx context.Context, q ethereum.FilterQuery) *LogStream {
	stream := &LogStream{
		c:   c,
		ctx: ctx,
		q:   q,
	}
	if q.FromBlock != nil && q.FromBlock.IsUint64() {
		n := q.FromBlock.Uint64()
		stream.from = &n
	}

	return stream
}

// From starts a stream at an inclusive block number.
func (s *LogStream) From(n uint64) *LogStream {
	copy := *s
	copy.from = &n

	return &copy
}

// Resume starts at the cursor's block, skipping already-processed canonical logs.
func (s *LogStream) Resume(cursor Cursor) *LogStream {
	copy := *s
	copy.from = &cursor.Block
	copy.cursor = &cursor

	return &copy
}

// Unconfirmed includes head logs and re-emits removed logs on reorgs.
func (s *LogStream) Unconfirmed() *LogStream {
	copy := *s
	copy.unconfirmed = true

	return &copy
}

// Between queries an inclusive historical range.
func (s *LogStream) Between(from uint64, to BlockRef) iter.Seq2[Log, error] {
	return func(yield func(Log, error) bool) {
		ctx, done, err := s.c.activity(s.ctx)
		if err != nil {
			yield(Log{}, err)
			return
		}
		defer done()

		bound, err := s.resolveHeight(ctx, to)
		if err != nil {
			yield(Log{}, err)
			return
		}

		s.scan(ctx, from, bound, 2000, yield)
	}
}

func (s *LogStream) resolveHeight(ctx context.Context, to BlockRef) (uint64, error) {
	if to == Latest {
		return s.c.BlockNumber(ctx)
	}

	block, err := s.c.Block(ctx, to)
	if err != nil {
		return 0, err
	}

	return block.NumberU64(), nil
}

func (s *LogStream) scan(ctx context.Context, from, to, size uint64, yield func(Log, error) bool) bool {
	if from > to {
		return true
	}

	for {
		end := from + min(to-from, size-1)
		query := s.q
		query.FromBlock = new(big.Int).SetUint64(from)
		query.ToBlock = new(big.Int).SetUint64(end)

		logs, err := s.c.FilterLogs(ctx, query)
		if err != nil {
			if size > 1 && ctx.Err() == nil && (pageLimit(err) || errors.Is(err, context.DeadlineExceeded)) {
				size = max(1, size/2)
				continue
			}

			yield(Log{}, err)

			return false
		}

		slices.SortFunc(logs, func(a, b types.Log) int {
			if a.BlockNumber < b.BlockNumber || a.BlockNumber == b.BlockNumber && a.Index < b.Index {
				return -1
			}

			if a.BlockNumber == b.BlockNumber && a.Index == b.Index {
				return 0
			}

			return 1
		})

		for _, raw := range logs {
			if s.cursor != nil && raw.BlockNumber == s.cursor.Block && raw.BlockHash == s.cursor.Hash && raw.Index <= s.cursor.Index {
				continue
			}

			if !yield(Log{
				raw,
			}, nil) {
				return false
			}
		}

		if end == to {
			return true
		}

		from = end + 1
		size = min(2000, size*2)
	}
}

func pageLimit(err error) bool {
	var e interface{ ErrorCode() int }
	if errors.As(err, &e) && e.ErrorCode() == -32005 {
		return true
	}

	message := strings.ToLower(err.Error())

	var rpcErr *RPCError
	if errors.As(err, &rpcErr) {
		message = strings.ToLower(rpcErr.Message)
	}

	return strings.Contains(message, "too many results") || strings.Contains(message, "query returned more") || strings.Contains(message, "block range") || strings.Contains(message, "response size") || strings.Contains(message, "response exceeds")
}

type watchedBlock struct {
	hash common.Hash
	logs []Log
}

// Watch follows canonical blocks until the context ends or iteration stops.
// Recent unconfirmed blocks are retained for removal notifications.
func (s *LogStream) Watch() iter.Seq2[Log, error] {
	return func(yield func(Log, error) bool) {
		ctx, done, err := s.c.activity(s.ctx)
		if err != nil {
			yield(Log{}, err)
			return
		}
		defer done()

		head, err := s.c.BlockNumber(ctx)
		if err != nil {
			yield(Log{}, err)
			return
		}

		next := head
		if s.from == nil && head < math.MaxUint64 {
			next++
		}

		if s.from != nil {
			next = *s.from
		}

		seen := make(map[uint64]watchedBlock)
		first := next

		var (
			lastNumber uint64
			lastHash   common.Hash
		)

		interval := max(250*time.Millisecond, min(s.c.chain.BlockTime, 3*time.Second))

		heads := s.c.newHeadFeed(ctx)
		defer heads.close()

		for ctx.Err() == nil {
			head, err = s.c.BlockNumber(ctx)
			if err != nil {
				if ctx.Err() != nil {
					return
				}

				if !IsRetryable(err) {
					yield(Log{}, err)
					return
				}

				if !heads.wait(ctx, interval, s.c) {
					return
				}

				continue
			}

			if s.unconfirmed && lastHash != (common.Hash{}) {
				reorg := head < lastNumber
				if !reorg {
					header, err := s.c.header(ctx, new(big.Int).SetUint64(lastNumber))
					if err != nil && !errors.Is(err, ethereum.NotFound) {
						if ctx.Err() == nil {
							yield(Log{}, err)
						}

						return
					}

					reorg = err != nil || header.Hash() != lastHash
				}

				if reorg {
					if !s.recheck(ctx, head, seen, yield) {
						return
					}

					next = first
					if head >= 128 {
						next = max(first, head-128)
					}

					lastHash = common.Hash{}
				}
			}

			tip := head

			conf := s.c.cfg.Confirmations - 1
			if !s.unconfirmed && head < conf {
				if !heads.wait(ctx, interval, s.c) {
					return
				}

				continue
			}

			if !s.unconfirmed {
				tip -= conf
			}

			if next <= tip {
				if !s.unconfirmed {
					if !s.scan(ctx, next, tip, 2000, yield) {
						return
					}
				} else {
					// Limit buffering to one page while checking that the log
					// query and the previous page still share a canonical chain.
					tip = next + min(tip-next, 1999)

					logs, hash, err := s.unconfirmedPage(ctx, next, tip, lastNumber, lastHash)
					if err != nil {
						if ctx.Err() == nil {
							yield(Log{}, err)
						}

						return
					}

					if hash == (common.Hash{}) {
						if !heads.wait(ctx, interval, s.c) {
							return
						}

						continue
					}

					lastNumber, lastHash = tip, hash

					for _, l := range logs {
						block := seen[l.BlockNumber]
						if slices.ContainsFunc(block.logs, func(existing Log) bool {
							return existing.BlockHash == l.BlockHash && existing.Index == l.Index
						}) {
							continue
						}

						block.hash = l.BlockHash
						block.logs = append(block.logs, l)

						seen[l.BlockNumber] = block
						if !yield(l, nil) {
							return
						}
					}
				}

				if tip == math.MaxUint64 {
					return
				}

				next = tip + 1
			}

			for n := range seen {
				if head > n && head-n > 128 {
					delete(seen, n)
				}
			}

			if next <= head && s.unconfirmed {
				continue
			}

			if !heads.wait(ctx, interval, s.c) {
				return
			}
		}
	}
}

// unconfirmedPage returns a zero hash when its anchors changed during the scan.
func (s *LogStream) unconfirmedPage(ctx context.Context, from, tip, lastNumber uint64, lastHash common.Hash) ([]Log, common.Hash, error) {
	at := new(big.Int).SetUint64(tip)

	before, err := s.c.header(ctx, at)
	if err != nil {
		if errors.Is(err, ethereum.NotFound) {
			return nil, common.Hash{}, nil
		}

		return nil, common.Hash{}, err
	}

	var logs []Log

	s.scan(ctx, from, tip, 2000, func(l Log, scanErr error) bool {
		if scanErr != nil {
			err = scanErr
			return false
		}

		logs = append(logs, l)

		return true
	})

	if err != nil {
		return nil, common.Hash{}, err
	}

	after, err := s.c.header(ctx, at)
	if errors.Is(err, ethereum.NotFound) || err == nil && after.Hash() != before.Hash() {
		return nil, common.Hash{}, nil
	}

	if err != nil {
		return nil, common.Hash{}, err
	}

	if lastHash != (common.Hash{}) {
		previous, err := s.c.header(ctx, new(big.Int).SetUint64(lastNumber))
		if errors.Is(err, ethereum.NotFound) || err == nil && previous.Hash() != lastHash {
			return nil, common.Hash{}, nil
		}

		if err != nil {
			return nil, common.Hash{}, err
		}
	}

	for _, l := range logs {
		if l.BlockNumber == tip && l.BlockHash != before.Hash() {
			return nil, common.Hash{}, nil
		}
	}

	return logs, before.Hash(), nil
}

func (s *LogStream) recheck(ctx context.Context, head uint64, seen map[uint64]watchedBlock, yield func(Log, error) bool) bool {
	heights := make([]uint64, 0, len(seen))
	for n := range seen {
		heights = append(heights, n)
	}

	slices.Sort(heights)

	for _, n := range heights {
		block := seen[n]
		if n <= head {
			header, err := s.c.header(ctx, new(big.Int).SetUint64(n))
			if err != nil {
				if ctx.Err() == nil {
					yield(Log{}, err)
				}

				return false
			}

			if header.Hash() == block.hash {
				continue
			}
		}

		for _, l := range block.logs {
			l.Removed = true
			if !yield(l, nil) {
				return false
			}
		}

		delete(seen, n)
	}

	return true
}

type headFeed struct {
	link  *gethrpc.Client
	sub   *gethrpc.ClientSubscription
	heads chan *types.Header
	url   string
	retry time.Time
}

func (c *Client) newHeadFeed(ctx context.Context) *headFeed {
	f := new(headFeed)
	if _, ok := c.transport.(*defaultTransport); !ok {
		return f
	}

	f.url = c.cfg.WebSocket
	if f.url == "" {
		for _, endpoint := range c.endpoints {
			if strings.HasPrefix(endpoint.url, "ws") {
				f.url = endpoint.url
				break
			}
		}
	}

	f.connect(ctx, c)

	return f
}

func (f *headFeed) connect(ctx context.Context, c *Client) {
	if f.url == "" || f.link != nil || time.Now().Before(f.retry) {
		return
	}

	f.retry = time.Now().Add(10 * time.Second)

	dial, cancel := context.WithTimeout(ctx, min(c.cfg.Timeout, 3*time.Second))
	defer cancel()

	link, err := gethrpc.DialContext(dial, f.url)
	if err != nil {
		return
	}

	var chain hexutil.Uint64
	if err = link.CallContext(dial, &chain, "eth_chainId"); err != nil || uint64(chain) != c.ChainID() {
		link.Close()
		return
	}

	heads := make(chan *types.Header, 1)

	sub, err := link.EthSubscribe(dial, heads, "newHeads")
	if err != nil {
		link.Close()
		return
	}

	f.link, f.sub, f.heads = link, sub, heads
}

func (f *headFeed) close() {
	if f.link != nil {
		f.link.Close()
		f.link = nil
		f.sub = nil
		f.heads = nil
	}
}

func (f *headFeed) wait(ctx context.Context, interval time.Duration, c *Client) bool {
	f.connect(ctx, c)

	timer := time.NewTimer(interval)
	defer timer.Stop()

	var subscriptionErr <-chan error
	if f.sub != nil {
		subscriptionErr = f.sub.Err()
	}

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	case <-f.heads:
		return true
	case err := <-subscriptionErr:
		if err != nil && c.logger != nil {
			c.logger.Debug("evmkit WebSocket head subscription disconnected")
		}

		f.close()

		return true
	}
}

// Chan adapts a stream to a channel. Cancel ctx when the consumer stops.
func (s *LogStream) Chan(ctx context.Context, bufferSize int) <-chan LogResult {
	out := make(chan LogResult, max(0, bufferSize))

	ctx, done, err := s.c.activity(ctx)
	if err != nil {
		close(out)
		return out
	}

	go func() {
		defer done()
		defer close(out)

		stream := *s

		stream.ctx = ctx
		for l, err := range stream.Watch() {
			select {
			case out <- LogResult{
				l,
				err,
			}:
			case <-ctx.Done():
				return
			}
		}
	}()

	return out
}

// LogResult is an event or a terminal stream error.
type LogResult struct {
	Log Log
	Err error
}

// SubscribeFilterLogs implements the go-ethereum log subscriber.
func (c *Client) SubscribeFilterLogs(ctx context.Context, q ethereum.FilterQuery, out chan<- types.Log) (ethereum.Subscription, error) {
	ctx, done, err := c.activity(ctx)
	if err != nil {
		return nil, err
	}

	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer done()

		child, cancel := context.WithCancel(ctx)
		defer cancel()

		stopped := make(chan struct{})
		go func() {
			defer close(stopped)

			select {
			case <-quit:
				cancel()
			case <-child.Done():
			}
		}()

		defer func() {
			cancel()
			<-stopped
		}()

		for l, err := range c.Events(child, q).Unconfirmed().Watch() {
			if err != nil {
				return err
			}

			select {
			case out <- l.Log:
			case <-child.Done():
				return nil
			}
		}

		return nil
	}), nil
}

// HeadChanges yields wake-up hints immediately and after new-head notifications
// or the polling interval. Read canonical state after each hint. Iteration owns
// the subscription and closes it when the caller stops or the context ends.
func (c *Client) HeadChanges(ctx context.Context, interval time.Duration) iter.Seq2[struct{}, error] {
	return func(yield func(struct{}, error) bool) {
		ctx, done, err := c.activity(ctx)
		if err != nil {
			yield(struct{}{}, err)
			return
		}
		defer done()

		if interval <= 0 {
			interval = time.Second
		}

		feed := c.newHeadFeed(ctx)
		defer feed.close()

		for ctx.Err() == nil {
			if !yield(struct{}{}, nil) {
				return
			}

			if !feed.wait(ctx, interval, c) {
				break
			}
		}

		if err := ctx.Err(); err != nil {
			yield(struct{}{}, err)
		}
	}
}
