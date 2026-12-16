package indexer

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"math/big"
	"math/rand/v2"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/bpradana/evmkit"
	ethereum "github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/rpc"
)

func (i *Indexer[T]) header(ctx context.Context, number uint64) (*types.Header, error) {
	h, err := i.client.HeaderByNumber(ctx, new(big.Int).SetUint64(number))
	if err != nil {
		return nil, err
	}

	if h == nil || h.Number == nil || !h.Number.IsUint64() || h.Number.Uint64() != number {
		return nil, fmt.Errorf("%w: invalid header at %d", evmkit.ErrInvalidRPCResponse, number)
	}

	return h, nil
}

func (i *Indexer[T]) head(ctx context.Context) (uint64, *uint64, error) {
	head, err := i.client.BlockNumber(ctx)
	if err != nil {
		return 0, nil, err
	}

	if head > math.MaxInt64 {
		return head, nil, evmkit.ErrInvalidRPCResponse
	}

	if i.cfg.Finality.mode == 2 {
		if head < i.cfg.Finality.depth {
			return head, nil, nil
		}

		eligible := head - i.cfg.Finality.depth

		return head, &eligible, nil
	}

	if i.cfg.Finality.mode == 3 {
		return head, &head, nil
	}

	tag := int64(rpc.FinalizedBlockNumber)
	if i.cfg.Finality.mode == 1 {
		tag = int64(rpc.SafeBlockNumber)
	}

	eligible, err := i.client.HeaderByNumber(ctx, big.NewInt(tag))
	if err != nil {
		return head, nil, fmt.Errorf("%w: select a supported finality tag or explicit confirmations: %w", ErrFinality, err)
	}

	if eligible == nil || eligible.Number == nil || !eligible.Number.IsUint64() || eligible.Number.Uint64() > math.MaxInt64 {
		return head, nil, evmkit.ErrInvalidRPCResponse
	}

	number := min(head, eligible.Number.Uint64())

	return head, &number, nil
}

func (i *Indexer[T]) sync(ctx context.Context, start uint64, owner string, checkpoint *Checkpoint, target *uint64) error {
	_, eligible, err := i.head(ctx)
	if err != nil {
		return err
	}

	if checkpoint != nil {
		header, err := i.header(ctx, checkpoint.Number)
		if errors.Is(err, ethereum.NotFound) || errors.Is(err, evmkit.ErrNotFound) || err == nil && header.Hash() != checkpoint.Hash {
			if i.cfg.Finality.mode != 3 {
				return fmt.Errorf("%w: committed block %d (%s)", ErrCanonical, checkpoint.Number, checkpoint.Hash)
			}

			checkpoint, err = i.rewind(ctx, owner, checkpoint)
		}

		if err != nil {
			return err
		}

		start = checkpoint.Number + 1
	}

	if target != nil {
		if eligible == nil || *target > *eligible {
			return fmt.Errorf("%w: requested block %d is not yet eligible", ErrFinality, *target)
		}

		eligible = target
	}

	if eligible == nil {
		return nil
	}

	workers := i.cfg.Workers

	var known []discovered

	dynamic := i.hasDiscovery()
	if dynamic {
		workers = 1

		err := i.transact(ctx, func(_ T, q Queries) error {
			var err error

			known, err = i.loadDiscoveries(ctx, q)

			return err
		})
		if err != nil {
			return err
		}
	}

	rangeSize := min(16, i.cfg.BlockRange)

	for start <= *eligible {
		batchSize := workers
		if rangeSize > 0 {
			batchSize = rangeSize
		}

		count := int(min(*eligible-start+1, uint64(batchSize)))

		finalizedRange := rangeSize > 0 && i.cfg.Finality.mode == 0

		fetched := i.fetchBatch(ctx, start, count, dynamic || rangeSize > 0)
		if rangeSize > 0 {
			density, err := i.fetchRange(ctx, start, fetched)
			if errors.Is(err, ErrRangeDensity) && count > 1 {
				rangeSize = max(1, count/2)
				continue
			}

			if err != nil {
				return err
			}

			rangeSize = nextRange(rangeSize, i.cfg.BlockRange, density)
		}

		if finalizedRange {
			if err := i.verifyFinalizedRange(ctx, fetched, checkpoint); err != nil {
				return err
			}
		}

		for _, data := range fetched {
			if data.err != nil {
				return data.err
			}

			h := data.header

			number := h.Number.Uint64()
			if !finalizedRange && checkpoint != nil && h.ParentHash != checkpoint.Hash {
				return fmt.Errorf("%w: block %d does not extend checkpoint %s", ErrCanonical, number, checkpoint.Hash)
			}

			sources := i.sources
			logs := data.logs

			var created []discovered

			if dynamic {
				var err error

				logs, sources, created, err = i.fetchWithDiscovery(ctx, h, known)
				if err != nil {
					return err
				}
			}

			if !finalizedRange {
				if err := i.verifyHeader(ctx, h); err != nil {
					return err
				}
			}

			started := time.Now()
			err = i.apply(ctx, owner, checkpoint, h, logs, sources, created)
			i.observe("block_commit", started, len(logs), err)

			if err != nil {
				return fmt.Errorf("indexer: commit block %d: %w", number, err)
			}

			known = append(known, created...)

			checkpoint = &Checkpoint{
				Number: number,
				Hash:   h.Hash(),
			}

			if i.cfg.Logger != nil {
				i.cfg.Logger.DebugContext(ctx, "indexer committed block", "indexer", i.cfg.Name, "block", number, "logs", len(logs))
			}
		}

		start += uint64(count)
	}

	return nil
}

func (i *Indexer[T]) verifyHeader(ctx context.Context, expected *types.Header) (err error) {
	started := time.Now()
	defer func() {
		i.observe("canonical_recheck", started, 1, err)
	}()

	number := expected.Number.Uint64()

	current, err := i.header(ctx, number)
	if err != nil {
		return err
	}

	if current.Hash() != expected.Hash() {
		return fmt.Errorf("%w: block %d changed while fetching", ErrCanonical, number)
	}

	return nil
}

type fetchedBlock struct {
	header *types.Header
	logs   []types.Log
	err    error
}

func (i *Indexer[T]) fetchBatch(ctx context.Context, start uint64, count int, headersOnly bool) []fetchedBlock {
	batch := make([]fetchedBlock, count)

	var workers sync.WaitGroup

	limit := min(len(batch), i.cfg.Workers)
	for offset := range limit {
		workers.Go(func() {
			for n := offset; n < count; n += limit {
				h, err := i.header(ctx, start+uint64(n))
				if err != nil {
					batch[n].err = err
					continue
				}

				batch[n].header = h
				if i.cfg.ReplayFrom != "" {
					cached, err := i.storedBlock(ctx, i.cfg.ReplayFrom, h.Number.Uint64())
					if err != nil || cached.checkpoint.Hash != h.Hash() || cached.parent != h.ParentHash {
						batch[n].err = fmt.Errorf("indexer: replay cache cannot verify block %d: %w", h.Number.Uint64(), errors.Join(ErrCanonical, err))
						continue
					}

					batch[n].logs = cached.logs
				} else if !headersOnly {
					batch[n].logs, batch[n].err = i.fetch(ctx, h, i.sources)
				}
			}
		})
	}

	workers.Wait()

	return batch
}

func (i *Indexer[T]) fetch(ctx context.Context, header *types.Header, sources []Source[T]) ([]types.Log, error) {
	blockHash := header.Hash()
	number := header.Number.Uint64()

	var logs []types.Log

	const maxBlockLogs = 100_000

	for _, query := range logQueries(blockHash, number, sources) {
		started := time.Now()
		result, err := i.client.FilterLogs(ctx, query)
		i.observe("log_query", started, len(result), err)

		if err != nil {
			return nil, fmt.Errorf("indexer: fetch logs at block %d (%s): %w", number, blockHash, err)
		}

		if len(result) > maxBlockLogs-len(logs) {
			return nil, fmt.Errorf("indexer: log limit at block %d (%s); narrow deployment or event filters", number, blockHash)
		}

		for _, log := range result {
			if log.Removed || log.BlockHash != blockHash || log.BlockNumber != number ||
				log.TxHash == (common.Hash{}) || !slices.Contains(query.Addresses, log.Address) ||
				!matchesQuery(query.Topics, log.Topics) {
				return nil, fmt.Errorf("%w: unexpected log at block %d (%s), index %d", ErrCanonical, number, blockHash, log.Index)
			}
		}

		logs = append(logs, result...)
	}

	return orderLogs(logs)
}

func logQueries[T any](hash common.Hash, number uint64, sources []Source[T]) []ethereum.FilterQuery {
	var queries []ethereum.FilterQuery

	groups := map[string]int{}

	for _, source := range sources {
		if source.deployment.StartBlock > number {
			continue
		}

		address := source.deployment.Address

		handlers := slices.Clone(source.handlers)
		for _, rule := range source.discoveries {
			handlers = append(handlers, rule.match)
		}

		for _, handler := range handlers {
			key := fmt.Sprint(handler.topics)

			j, ok := groups[key]
			if !ok {
				j = len(queries)
				groups[key] = j

				queries = append(queries, ethereum.FilterQuery{
					BlockHash: &hash,
					Topics:    handler.topics,
				})
			}

			if !slices.Contains(queries[j].Addresses, address) {
				queries[j].Addresses = append(queries[j].Addresses, address)
			}
		}
	}

	return queries
}

func matchesQuery(filter [][]common.Hash, topics []common.Hash) bool {
	if len(topics) < len(filter) {
		return false
	}

	for j, alternatives := range filter {
		if len(alternatives) != 0 && !slices.Contains(alternatives, topics[j]) {
			return false
		}
	}

	return true
}

func orderLogs(logs []types.Log) ([]types.Log, error) {
	slices.SortFunc(logs, func(a, b types.Log) int {
		if n := cmp.Compare(a.TxIndex, b.TxIndex); n != 0 {
			return n
		}

		return cmp.Compare(a.Index, b.Index)
	})

	seen := make(map[uint]int, len(logs))

	result := logs[:0]
	for _, log := range logs {
		if index, ok := seen[log.Index]; ok {
			if !reflect.DeepEqual(result[index], log) {
				return nil, fmt.Errorf("%w: conflicting log index %d at block %d", ErrCanonical, log.Index, log.BlockNumber)
			}

			continue
		}

		seen[log.Index] = len(result)
		result = append(result, log)
	}

	return result, nil
}

func (i *Indexer[T]) dispatch(ctx context.Context, tx T, logs []types.Log, sources []Source[T]) error {
	for _, log := range logs {
		for _, source := range sources {
			if source.deployment.Address != log.Address || source.deployment.StartBlock > log.BlockNumber {
				continue
			}

			for index, handler := range source.handlers {
				if !handler.anonymous && len(log.Topics) > 0 && log.Topics[0] == handler.topics[0][0] && len(log.Topics) != handler.topicCount {
					return &ProcessingError{
						Name:      i.cfg.Name,
						Signature: handler.signature,
						Log:       log,
						Handler:   index,
						Cause:     ErrDecode,
					}
				}

				if !handler.matches(log.Topics) {
					continue
				}

				if err := ctx.Err(); err != nil {
					return err
				}

				started := time.Now()
				err := handler.dispatch(ctx, tx, log)
				i.observe("handler", started, 1, err)

				if err != nil {
					return &ProcessingError{
						Name:      i.cfg.Name,
						Signature: handler.signature,
						Log:       log,
						Handler:   index,
						Cause:     err,
					}
				}
			}
		}
	}

	return nil
}

func (i *Indexer[T]) retry(ctx context.Context, work func() error) error {
	for attempt := 1; ; attempt++ {
		err := work()
		if err == nil || attempt >= i.cfg.RetryAttempts || !i.retryable(err) {
			return err
		}

		if i.cfg.Logger != nil {
			i.cfg.Logger.WarnContext(ctx, "indexer retry", "indexer", i.cfg.Name, "attempt", attempt)
		}

		delay := min(5*time.Second, 100*time.Millisecond<<(attempt-1))

		timer := time.NewTimer(delay/2 + rand.N(delay/2))
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func (i *Indexer[T]) retryable(err error) bool {
	var processing *ProcessingError
	if errors.As(err, &processing) {
		return !errors.Is(err, ErrDecode) && i.cfg.RetryHandler != nil && i.cfg.RetryHandler(processing.Cause)
	}

	return errors.Is(err, evmkit.ErrUnavailable) || errors.Is(err, evmkit.ErrRateLimited) || errors.Is(err, ErrCommitUnknown)
}
