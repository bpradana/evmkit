package evmkit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strconv"
	"time"

	ethereum "github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
)

// Pending represents a submitted, prepared, simulated, or failed transaction.
type Pending struct {
	w     *Wallet
	tx    *types.Transaction
	entry Entry
	dry   bool
	err   error
}

func failed(err error) *Pending {
	return &Pending{
		err: err,
	}
}

// Completed returns a successful no-op, for cases such as sufficient allowance.
func Completed() *Pending {
	return &Pending{}
}

// Hash returns the signed hash, if available, and any submission error.
func (p *Pending) Hash() (common.Hash, error) {
	if p.tx == nil {
		return common.Hash{}, p.err
	}

	return p.tx.Hash(), p.err
}

// Nonce returns the signed transaction's nonce, or zero before signing.
func (p *Pending) Nonce() uint64 {
	if p.tx == nil {
		return 0
	}

	return p.tx.Nonce()
}

// Err returns the immediate preparation or submission error.
//
// Check the error returned by the wallet operation in new code.
func (p *Pending) Err() error {
	return p.err
}

// Receipt embeds the go-ethereum receipt and identifies synthetic results.
type Receipt struct {
	*types.Receipt
	DryRun bool
	// NoOp indicates no transaction was required. Block and transaction fields are unset.
	NoOp bool
}

type waitOptions struct {
	confirmations uint64
	finalized     bool
	every         time.Duration
	maxFee        *big.Int
}

// WaitOption customizes the inclusion check for a Pending.
type WaitOption func(*waitOptions)

// Confirmations requests a minimum number of confirmations, including inclusion.
func Confirmations(n uint64) WaitOption {
	return func(o *waitOptions) {
		o.confirmations = n
	}
}

// UntilFinalized waits for the chain's finalized head.
func UntilFinalized() WaitOption {
	return func(o *waitOptions) {
		o.finalized = true
	}
}

// AutoSpeedUp periodically replaces a pending transaction under a caller-supplied fee cap.
func AutoSpeedUp(every time.Duration, maxFee *big.Int) WaitOption {
	return func(o *waitOptions) {
		o.every, o.maxFee = every, maxFee
	}
}

// Wait follows the transaction until it reaches the selected confirmation target.
func (p *Pending) Wait(ctx context.Context, opts ...WaitOption) (*Receipt, error) {
	receipt, _, err := p.wait(ctx, opts)
	return receipt, err
}

func (p *Pending) wait(ctx context.Context, opts []WaitOption) (*Receipt, Entry, error) {
	if p.err != nil && !errors.Is(p.err, ErrBroadcastUnknown) && !errors.Is(p.err, ErrNonceTooLow) && !errors.Is(p.err, ErrBroadcastAcknowledged) {
		return nil, Entry{}, p.err
	}

	if p.tx == nil {
		if p.err != nil {
			return nil, Entry{}, p.err
		}

		return &Receipt{
			Receipt: &types.Receipt{
				Status: types.ReceiptStatusSuccessful,
			},
			NoOp: true,
		}, Entry{}, nil
	}

	if p.dry {
		return &Receipt{
			Receipt: &types.Receipt{
				TxHash: p.tx.Hash(),
				Status: types.ReceiptStatusSuccessful,
				Type:   p.tx.Type(),
			},
			DryRun: true,
		}, p.entry, nil
	}

	c := p.w.c

	ctx, done, err := c.activity(ctx)
	if err != nil {
		return nil, Entry{}, errors.Join(ErrBroadcastUnknown, err)
	}
	defer done()

	o := waitOptions{
		confirmations: c.cfg.Confirmations,
	}
	for _, opt := range opts {
		opt(&o)
	}

	if o.confirmations == 0 || o.every != 0 && (o.every < 0 || o.maxFee == nil || o.maxFee.Sign() <= 0) {
		return nil, Entry{}, ErrInvalidWaitOptions
	}

	active := p
	nextBump := time.Now().Add(o.every)
	interval := max(250*time.Millisecond, min(c.chain.BlockTime, 3*time.Second))

	for {
		if ctx.Err() != nil {
			return nil, Entry{}, errors.Join(ErrBroadcastUnknown, ctx.Err())
		}

		candidates, err := p.candidates(ctx)
		if err != nil {
			return nil, Entry{}, errors.Join(ErrBroadcastUnknown, err)
		}

		foundReceipt := false
		receiptsMissing := true

		for _, candidate := range candidates {
			receipt, err := c.Receipt(ctx, candidate.Hash)
			if err != nil {
				if !errors.Is(err, ErrNotFound) {
					if !IsRetryable(err) && ctx.Err() == nil {
						return nil, Entry{}, err
					}

					receiptsMissing = false
				}

				continue
			}

			if receipt.BlockNumber == nil || receipt.TxHash != candidate.Hash {
				return nil, Entry{}, fmt.Errorf("%w: malformed transaction receipt", ErrInvalidRPCResponse)
			}

			foundReceipt = true

			confirmed, err := c.confirmed(ctx, receipt, o)
			if err != nil {
				if IsRetryable(err) || ctx.Err() != nil {
					continue
				}

				return nil, Entry{}, err
			}

			if !confirmed {
				continue
			}

			winner, err := p.w.fromEntry(candidate)
			if err != nil {
				return nil, Entry{}, err
			}

			if o.finalized {
				if err := p.settle(ctx, candidates, receipt); err != nil {
					return &Receipt{
						Receipt: receipt,
					}, candidate, journalError(err)
				}
			}

			if !o.finalized {
				p.monitorReceipt(receipt, winner.tx)
			}

			if c.hooks.OnConfirm != nil {
				c.hooks.OnConfirm(TxInfo{
					winner.tx,
					false,
					receipt.TxHash,
				})
			}

			result := &Receipt{
				Receipt: receipt,
			}
			if receipt.Status == types.ReceiptStatusFailed {
				return result, candidate, p.minedRevert(ctx, winner.tx, receipt)
			}

			if candidate.Hash != p.entry.Hash && (candidate.Cancellation != p.entry.Cancellation || !sameCall(winner.tx, p.tx)) {
				return result, candidate, ErrReplaced
			}

			return result, candidate, nil
		}

		if receiptsMissing && !foundReceipt {
			if r, err := p.externalReplacement(ctx, o, candidates); err != nil {
				if o.finalized {
					if storeErr := p.settle(ctx, candidates, nil); storeErr != nil {
						return r, Entry{}, errors.Join(err, journalError(storeErr))
					}
				}

				return r, Entry{}, err
			}
		}

		if !foundReceipt {
			if newest := candidates[len(candidates)-1]; newest.Hash != active.entry.Hash {
				active, err = p.w.fromEntry(newest)
				if err != nil {
					return nil, Entry{}, err
				}
			}

			if _, err := c.Transaction(ctx, active.tx.Hash()); errors.Is(err, ErrNotFound) {
				err = p.w.broadcast(ctx, active, false)
				if err != nil && !errors.Is(err, ErrBroadcastUnknown) && !errors.Is(err, ErrNonceTooLow) && !errors.Is(err, ErrUnderpriced) {
					return nil, Entry{}, err
				}
			}

			if o.every > 0 && !time.Now().Before(nextBump) {
				next, err := active.SpeedUp(ctx, BumpMaxFee(o.maxFee))
				if err != nil && !errors.Is(err, ErrBroadcastUnknown) {
					return nil, Entry{}, err
				}

				if next != nil {
					active = next
				}

				nextBump = time.Now().Add(o.every)
			}
		}

		if err = pause(ctx, interval); err != nil {
			return nil, Entry{}, errors.Join(ErrBroadcastUnknown, err)
		}
	}
}

func (p *Pending) candidates(ctx context.Context) ([]Entry, error) {
	entries, _, err := p.attempts(ctx)
	return entries, err
}

// attempts follows journaled replacement links for this payment. Another
// payment can share a nonce when independent allocators race.
func (p *Pending) attempts(ctx context.Context) ([]Entry, bool, error) {
	var (
		entries []Entry
		err     error
	)
	if history, ok := p.w.c.journal.(JournalHistory); ok {
		entries, err = history.ByNonce(ctx, p.entry.From, p.entry.Nonce)
	} else {
		entries, err = p.w.c.journal.Open(ctx, p.entry.From)
	}

	if err != nil {
		return nil, false, journalError(err)
	}

	byHash := map[common.Hash]Entry{
		p.entry.Hash: p.entry,
	}
	children := make(map[common.Hash][]common.Hash)

	for _, entry := range entries {
		if entry.ChainID != p.entry.ChainID || entry.From != p.entry.From || entry.Nonce != p.entry.Nonce {
			continue
		}

		byHash[entry.Hash] = entry
	}

	for hash, entry := range byHash {
		children[entry.Replaces] = append(children[entry.Replaces], hash)
	}

	var candidates []Entry

	queue := []common.Hash{p.entry.Hash}
	for len(queue) > 0 {
		hash := queue[len(queue)-1]
		queue = queue[:len(queue)-1]

		entry, ok := byHash[hash]
		if !ok || entry.Payload != p.entry.Payload || entry.Key != p.entry.Key {
			continue
		}

		delete(byHash, hash)

		candidates = append(candidates, entry)

		queue = append(queue, children[hash]...)
		if entry.Replaces != (common.Hash{}) {
			queue = append(queue, entry.Replaces)
		}
	}

	if len(candidates) == 0 {
		return nil, false, journalError(errors.New("journal changed transaction identity"))
	}

	// Follow replacement ancestry before using timestamps, which may differ
	// between processes.
	parents := make(map[common.Hash]common.Hash, len(candidates))
	for _, entry := range candidates {
		parents[entry.Hash] = entry.Replaces
	}

	depth := make(map[common.Hash]int, len(candidates))
	for _, entry := range candidates {
		for parent := entry.Replaces; parent != (common.Hash{}) && depth[entry.Hash] < len(candidates); parent = parents[parent] {
			depth[entry.Hash]++
		}
	}

	slices.SortFunc(candidates, func(a, b Entry) int {
		if order := depth[a.Hash] - depth[b.Hash]; order != 0 {
			return order
		}

		if order := a.CreatedAt.Compare(b.CreatedAt); order != 0 {
			return order
		}

		return bytes.Compare(a.Hash[:], b.Hash[:])
	})

	return candidates, len(byHash) != 0, nil
}

func (p *Pending) settle(ctx context.Context, entries []Entry, receipt *types.Receipt) error {
	var hash common.Hash
	if receipt != nil {
		hash = receipt.TxHash
		for _, entry := range entries {
			if entry.Hash != hash {
				continue
			}

			if _, ok := p.w.c.journal.(JournalHistory); !ok && entry.Replaces != (common.Hash{}) {
				// Keep replacement ancestry in Open for legacy journals.
				return nil
			}

			entry.State = EntryFinal

			entry.Settlement = &Settlement{
				BlockNumber: receipt.BlockNumber.Uint64(),
				BlockHash:   receipt.BlockHash,
				Status:      receipt.Status,
				GasUsed:     receipt.GasUsed,
				FinalizedAt: time.Now(),
			}
			if err := p.w.c.journal.Put(ctx, entry); err != nil {
				return err
			}

			break
		}
	}

	for _, entry := range entries {
		if entry.Hash == hash {
			continue
		}

		entry.State = EntrySuperseded
		if err := p.w.c.journal.Put(ctx, entry); err != nil {
			return err
		}
	}

	return nil
}

func (c *Client) confirmed(ctx context.Context, r *types.Receipt, o waitOptions) (bool, error) {
	canonical, err := c.header(ctx, r.BlockNumber)
	if errors.Is(err, ethereum.NotFound) {
		return false, nil
	}

	if err != nil {
		return false, err
	}

	if canonical.Hash() != r.BlockHash {
		return false, nil
	}

	if o.finalized {
		head, err := c.header(ctx, big.NewInt(-3))
		return err == nil && head.Number.Cmp(r.BlockNumber) >= 0, err
	}

	if o.confirmations == 1 {
		return true, nil
	}

	head, err := c.BlockNumber(ctx)
	height := r.BlockNumber.Uint64()

	return err == nil && head >= height && head-height >= o.confirmations-1, err
}

func (p *Pending) minedRevert(ctx context.Context, tx *types.Transaction, r *types.Receipt) error {
	reverted := &RevertError{
		TxHash: tx.Hash(),
	}
	if !p.w.c.cfg.RevertTrace {
		return reverted
	}

	var trace json.RawMessage
	if err := p.w.c.RPC().CallContext(ctx, &trace, "debug_traceTransaction", tx.Hash(), map[string]any{"tracer": "callTracer"}); err != nil {
		reverted.Cause = err
		return reverted
	}

	var result struct {
		Error  string
		Output hexutil.Bytes
	}
	if err := json.Unmarshal(trace, &result); err == nil && result.Error != "" && len(result.Output) != 0 {
		reverted = p.w.c.decodeRevert(&RPCError{
			Data: json.RawMessage(strconv.Quote(hexutil.Encode(result.Output))),
		}, false)
		reverted.TxHash = tx.Hash()
	}

	reverted.Trace = trace

	return reverted
}

func sameCall(a, b *types.Transaction) bool {
	toA, toB := a.To(), b.To()
	return (toA == nil && toB == nil || toA != nil && toB != nil && *toA == *toB) && a.Value().Cmp(b.Value()) == 0 && bytes.Equal(a.Data(), b.Data())
}

// Outcome records which transaction consumed a pending nonce.
type Outcome string

const (
	// Executed indicates the original payment or another non-cancellation was mined.
	Executed Outcome = "executed"
	// Cancelled indicates the cancellation self-transfer was mined.
	Cancelled Outcome = "cancelled"
)

// Resolve waits for finality and reports whether a journaled cancellation won.
func (p *Pending) Resolve(ctx context.Context) (Outcome, error) {
	r, e, err := p.wait(ctx, []WaitOption{UntilFinalized()})
	if r == nil || r.NoOp {
		return "", err
	}

	if e.Cancellation {
		return Cancelled, nil
	}

	if errors.Is(err, ErrReplaced) && e.Hash == (common.Hash{}) {
		return "", err
	}

	return Executed, err
}

type bumpOptions struct {
	percent float64
	maxFee  *big.Int
	all     bool
}

// BumpOption configures a replacement transaction.
type BumpOption func(*bumpOptions)

// BumpPercent sets the replacement increase. The minimum is 12.5%; blob transactions require 100%.
func BumpPercent(n float64) BumpOption {
	return func(o *bumpOptions) {
		o.percent = n
	}
}

// BumpMaxFee sets an additional ceiling for a replacement, in wei per gas.
// The same ceiling applies per unit of blob gas.
func BumpMaxFee(n *big.Int) BumpOption {
	return func(o *bumpOptions) {
		o.maxFee = n
	}
}

// SpeedUp signs a higher-fee version of the same transaction and nonce.
func (p *Pending) SpeedUp(ctx context.Context, opts ...BumpOption) (*Pending, error) {
	o := bumpOptions{
		percent: 12.5,
	}
	for _, opt := range opts {
		opt(&o)
	}

	return p.replace(ctx, false, o)
}

// Cancel attempts to replace the transaction with a zero-value self-transfer.
func (p *Pending) Cancel(ctx context.Context) (*Pending, error) {
	return p.replace(ctx, true, bumpOptions{
		percent: 12.5,
	})
}

func (p *Pending) replace(ctx context.Context, cancel bool, o bumpOptions) (*Pending, error) {
	if p.w == nil || p.tx == nil {
		return nil, fmt.Errorf("%w: replacement requires a signed transaction", ErrMissingTransaction)
	}

	if p.w.signer == nil || p.w.c.cfg.Mode != "live" || p.dry {
		return nil, ErrReadOnly
	}

	ctx, done, err := p.w.c.activity(ctx)
	if err != nil {
		return nil, err
	}
	defer done()

	state := p.w.c.account(p.entry.From)
	if err = state.lock(ctx); err != nil {
		return nil, err
	}
	defer state.unlock()

	if err = state.checkTransaction(ctx, nil); err != nil {
		return nil, err
	}

	if err = p.w.flushBlocked(ctx, state, true); err != nil {
		return nil, err
	}

	return p.replaceLocked(ctx, state, cancel, o)
}

func (p *Pending) replaceLocked(ctx context.Context, state *accountState, cancel bool, o bumpOptions) (*Pending, error) {
	w := p.w

	if math.IsNaN(o.percent) || math.IsInf(o.percent, 0) || o.percent > 1_000_000 {
		return nil, fmt.Errorf("%w: invalid replacement fee increase", ErrInvalidFees)
	}

	candidates, conflict, err := p.attempts(ctx)
	if err != nil {
		return nil, err
	}

	if conflict {
		return nil, ErrReplaced
	}

	for _, entry := range candidates {
		if _, err = w.c.Receipt(ctx, entry.Hash); err == nil {
			return nil, ErrAlreadyMined
		}

		if !errors.Is(err, ErrNotFound) {
			return nil, err
		}
	}

	base, err := w.fromEntry(candidates[len(candidates)-1])
	if err != nil {
		return nil, err
	}

	original := base.tx
	if original.Type() > types.SetCodeTxType {
		return nil, ErrUnsupportedReplacement
	}

	minimum := 12.5
	if original.Type() == types.BlobTxType {
		minimum = 100
	}

	step := int64(math.Ceil(max(minimum, o.percent) * 100))
	bump := func(n *big.Int) *big.Int {
		raised := new(big.Int).Mul(n, big.NewInt(10000+step))
		raised.Add(raised, big.NewInt(9999)).Div(raised, big.NewInt(10000))

		if raised.Cmp(n) == 0 {
			return raised.Add(raised, big.NewInt(1))
		}

		return raised
	}

	fees := Fees{
		MaxFee:         bump(original.GasFeeCap()),
		MaxPriorityFee: bump(original.GasTipCap()),
	}
	if original.Type() >= types.DynamicFeeTxType {
		header, err := w.c.HeaderByNumber(ctx, nil)
		if err != nil {
			return nil, err
		}

		if header.BaseFee != nil {
			market := new(big.Int).Add(header.BaseFee, fees.MaxPriorityFee)
			if market.Cmp(fees.MaxFee) > 0 {
				fees.MaxFee = market
			}
		}
	} else {
		price, err := w.c.SuggestGasPrice(ctx)
		if err != nil {
			return nil, err
		}

		fees = Fees{
			GasPrice: bump(original.GasPrice()),
		}
		if price.Cmp(fees.GasPrice) > 0 {
			fees.GasPrice = price
		}
	}

	if fees.price().BitLen() > 256 {
		return nil, ErrMaxFeeExceeded
	}

	if o.maxFee != nil && fees.price().Cmp(o.maxFee) > 0 {
		return nil, ErrMaxFeeExceeded
	}

	if err = w.c.checkFeeCap(fees.price()); err != nil {
		return nil, err
	}

	if !cancel && base.entry.Cancellation != p.entry.Cancellation {
		return nil, ErrReplaced
	}

	to := original.To()
	tx := Tx{
		Value:             original.Value(),
		Data:              original.Data(),
		Gas:               original.Gas(),
		AccessList:        original.AccessList(),
		AuthorizationList: original.SetCodeAuthorizations(),
		BlobSidecar:       original.BlobTxSidecar(),
	}

	if cancel {
		from := p.entry.From
		to = &from
		tx = Tx{
			Gas:         21_000,
			BlobSidecar: tx.BlobSidecar,
		}
	}

	if original.Type() == types.BlobTxType {
		tx.MaxFeePerBlobGas = bump(original.BlobGasFeeCap())
		if tx.MaxFeePerBlobGas.BitLen() > 256 || o.maxFee != nil && tx.MaxFeePerBlobGas.Cmp(o.maxFee) > 0 {
			return nil, ErrMaxFeeExceeded
		}

		if err := w.c.checkFeeCap(tx.MaxFeePerBlobGas); err != nil {
			return nil, err
		}
	}

	unsigned := w.transaction(tx, to, tx.Gas, fees, original.Nonce())

	build := func() (Entry, error) {
		signed, err := w.signTx(ctx, unsigned)
		if err != nil {
			return Entry{}, err
		}

		entry, err := w.entry(signed, p.entry.Payload, p.entry.Key)
		if err != nil {
			return Entry{}, err
		}

		entry.Replaces = original.Hash()
		entry.Cancellation = cancel || base.entry.Cancellation

		return entry, nil
	}

	var entry Entry
	if w.c.store != nil {
		entry, err = w.c.store.Update(ctx, p.entry.From, func(account AccountStore) (Entry, error) {
			entries, err := account.ByNonce(ctx, original.Nonce())
			if err != nil {
				return Entry{}, journalError(err)
			}

			var found bool

			for _, attempt := range entries {
				switch {
				case attempt.State == EntryFinal || attempt.State == EntrySuperseded:
					return Entry{}, ErrAlreadyMined
				case attempt.Replaces == original.Hash():
					return Entry{}, ErrNonceConflict
				case attempt.Hash == original.Hash():
					found = true
				}
			}

			if !found {
				return Entry{}, ErrNotFound
			}

			return build()
		})
	} else {
		entry, err = build()
		if err == nil {
			err = w.persist(ctx, state, entry, true)
		}
	}

	if entry.Hash == (common.Hash{}) {
		return nil, err
	}

	next, decodeErr := w.fromEntry(entry)
	if err == nil && decodeErr == nil {
		err = w.broadcast(ctx, next, o.all)
	}

	err = errors.Join(err, decodeErr)

	next.err = err
	if err == nil && w.c.hooks.OnReplace != nil {
		w.c.hooks.OnReplace(TxInfo{
			next.tx,
			true,
			next.tx.Hash(),
		})
	}

	return next, err
}

// String describes the transaction and its submission state for logging.
func (p *Pending) String() string {
	if p == nil {
		return "<nil>"
	}

	var summary string

	switch {
	case p.tx != nil:
		summary = fmt.Sprintf("tx %s nonce %d", p.tx.Hash(), p.tx.Nonce())
	case p.err != nil:
		summary = "tx failed before signing"
	default:
		return "tx no-op"
	}

	if p.err != nil {
		return fmt.Sprintf("%s: %v", summary, p.err)
	}

	if p.dry {
		return summary + " (dry run)"
	}

	return summary
}

// String describes the outcome, block, and gas cost for logging.
func (r *Receipt) String() string {
	switch {
	case r == nil:
		return "<nil>"
	case r.NoOp:
		return "tx no-op"
	case r.DryRun:
		return "tx dry run"
	case r.Receipt == nil:
		return "tx receipt unavailable"
	}

	outcome := "mined"
	if r.Status == types.ReceiptStatusFailed {
		outcome = "reverted"
	}

	summary := fmt.Sprintf("tx %s %s block %v · gas %d", r.TxHash, outcome, r.BlockNumber, r.GasUsed)
	if r.EffectiveGasPrice != nil {
		return fmt.Sprintf("%s @ %s wei", summary, r.EffectiveGasPrice)
	}

	return summary
}

// Attempt reports the stored submission state of a signed transaction.
// Receipt describes the provider's current observation. Canonical reports
// whether its block still belongs to the canonical chain. Finalized is set
// when the caller requested UntilFinalized and the provider verified it.
type Attempt struct {
	Hash       common.Hash
	Replaces   common.Hash
	Submission EntryState
	InMempool  bool
	Receipt    *types.Receipt
	Canonical  bool
	Finalized  bool
}

// Inspect reads the stored attempts, receipts and mempool visibility without
// signing or broadcasting. Absence from one provider is inconclusive.
func (p *Pending) Inspect(ctx context.Context, opts ...WaitOption) ([]Attempt, error) {
	if p == nil || p.tx == nil || p.w == nil || p.dry {
		return nil, ErrMissingTransaction
	}

	c := p.w.c

	ctx, done, err := c.activity(ctx)
	if err != nil {
		return nil, err
	}
	defer done()

	pending := p
	if errors.Is(p.err, ErrCommitUnknown) {
		pending, err = p.w.PendingByHash(ctx, p.entry.Nonce, p.entry.Hash)
		if err != nil {
			return nil, errors.Join(p.err, err)
		}
	}

	entries, err := pending.candidates(ctx)
	if err != nil {
		return nil, err
	}

	var policy waitOptions
	for _, opt := range opts {
		opt(&policy)
	}

	results := make([]Attempt, 0, len(entries))
	for _, entry := range entries {
		status := Attempt{
			Hash:       entry.Hash,
			Replaces:   entry.Replaces,
			Submission: entry.State,
		}

		receipt, err := c.Receipt(ctx, entry.Hash)
		switch {
		case err == nil:
			if receipt.BlockNumber == nil || receipt.TxHash != entry.Hash {
				return nil, ErrInvalidRPCResponse
			}

			status.Receipt = receipt

			status.Canonical, err = c.confirmed(ctx, receipt, waitOptions{
				confirmations: 1,
			})
			if err == nil && status.Canonical && policy.finalized {
				status.Finalized, err = c.confirmed(ctx, receipt, waitOptions{
					finalized: true,
				})
			}
		case errors.Is(err, ErrNotFound):
			var info *TxInfo

			info, err = c.Transaction(ctx, entry.Hash)
			if err == nil {
				status.InMempool = info.Pending
			} else if errors.Is(err, ErrNotFound) {
				err = nil
			}
		}

		if err != nil {
			return nil, err
		}

		results = append(results, status)
	}

	return results, nil
}
