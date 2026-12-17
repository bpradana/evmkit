package evmkit

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/ethereum/go-ethereum/common"
)

func (w *Wallet) resync(ctx context.Context, from common.Address, fill bool) error {
	n, err := w.c.Nonce(ctx, from)
	if err != nil {
		return err
	}

	open, err := w.c.store.Open(ctx, from)
	if err != nil {
		return journalError(err)
	}

	entries, next, err := recoveryAttempts(open, w.c.ChainID(), n)
	if err != nil {
		return err
	}

	if next-n > 1024 {
		return fmt.Errorf("%w: journal nonce span exceeds 1024; repair manually", ErrJournal)
	}

	for nonce := n; nonce < next; nonce++ {
		if e, ok := entries[nonce]; ok {
			p, err := w.fromEntry(e)
			if err != nil {
				return err
			}

			if err = w.broadcast(ctx, p, false); err != nil && !errors.Is(err, ErrNonceTooLow) {
				return err
			}

			continue
		}

		if !fill {
			return fmt.Errorf("%w: nonce %d is missing below journal head %d", ErrNonceConflict, nonce, next)
		}

		if err = w.fillGap(ctx, from, nonce); err != nil {
			return fmt.Errorf("evmkit: fill nonce %d: %w", nonce, err)
		}
	}

	return nil
}

// RepairOption changes which mutations Repair may perform.
type RepairOption func(*bool)

// FillNonceGaps authorizes zero-value self-transfers that consume gas.
func FillNonceGaps() RepairOption {
	return func(fill *bool) {
		*fill = true
	}
}

// Repair rebroadcasts stored attempts. Gaps are filled only when explicitly
// authorized with FillNonceGaps.
func (w *Wallet) Repair(ctx context.Context, opts ...RepairOption) error {
	fill := false
	for _, opt := range opts {
		opt(&fill)
	}

	if w.c.cfg.Mode != "live" {
		return ErrReadOnly
	}

	if w.signer == nil {
		return fmt.Errorf("%w: repair requires a signer", ErrNoSigner)
	}

	ctx, done, err := w.c.activity(ctx)
	if err != nil {
		return err
	}
	defer done()

	from := w.Address()

	state := w.c.account(from)
	if err = state.lock(ctx); err != nil {
		return err
	}
	defer state.unlock()

	return w.resync(ctx, from, fill)
}

func (w *Wallet) fillGap(ctx context.Context, from common.Address, nonce uint64) error {
	tx := Tx{
		To: from,
	}

	gas, err := w.recoveryGasLimit(ctx, tx)
	if err != nil {
		return fmt.Errorf("evmkit: estimate gap-fill gas: %w", err)
	}

	fees, err := w.c.fees(ctx, tx, txOptions{})
	if err != nil {
		return err
	}

	build := func() (Entry, error) {
		signed, err := w.signTx(ctx, w.transaction(tx, &from, gas, fees, nonce))
		if err != nil {
			return Entry{}, err
		}

		entry, err := w.entry(signed, common.Hash{}, "")
		entry.Cancellation = true

		return entry, err
	}

	network, err := w.c.Nonce(ctx, from)
	if err != nil {
		return err
	}

	entry, err := w.c.store.Update(ctx, from, func(account AccountStore) (Entry, error) {
		entries, err := account.ByNonce(ctx, nonce)
		if err != nil {
			return Entry{}, journalError(err)
		}

		if len(entries) != 0 {
			return Entry{}, ErrNonceConflict
		}

		if nonce < network {
			return Entry{}, ErrNonceTooLow
		}

		return build()
	})
	if err != nil {
		return err
	}

	pending, err := w.fromEntry(entry)
	if err != nil {
		return err
	}

	return w.broadcast(ctx, pending, false)
}

// RecoveryPlan lists known signed attempts and missing nonces above the
// provider's pending nonce. It reflects a snapshot that may change.
type RecoveryPlan struct {
	NetworkNonce uint64
	Attempts     []RecoveryAttempt
	Gaps         []uint64
}

// RecoveryAttempt identifies the stored attempt Repair can rebroadcast.
type RecoveryAttempt struct {
	Nonce uint64
	Hash  common.Hash
	State EntryState
}

// PlanRepair inspects the sender and journal without signing or broadcasting.
func (w *Wallet) PlanRepair(ctx context.Context) (RecoveryPlan, error) {
	if w.signer == nil {
		return RecoveryPlan{}, ErrNoSigner
	}

	return w.c.PlanRepair(ctx, w.Address())
}

// PlanRepair inspects the sender's configured journal without requiring a signer.
func (c *Client) PlanRepair(ctx context.Context, from common.Address) (RecoveryPlan, error) {
	var plan RecoveryPlan
	if c.cfg.Mode != "live" {
		return plan, ErrReadOnly
	}

	ctx, done, err := c.activity(ctx)
	if err != nil {
		return plan, err
	}
	defer done()

	plan.NetworkNonce, err = c.Nonce(ctx, from)
	if err != nil {
		return plan, err
	}

	entries, err := c.store.Open(ctx, from)
	if err != nil {
		return plan, journalError(err)
	}

	candidates, head, err := recoveryAttempts(entries, c.ChainID(), plan.NetworkNonce)
	if err != nil {
		return plan, err
	}

	if head-plan.NetworkNonce > 1024 {
		return plan, fmt.Errorf("%w: journal nonce span exceeds 1024", ErrJournal)
	}

	for nonce := plan.NetworkNonce; nonce < head; nonce++ {
		if candidate, found := candidates[nonce]; found {
			plan.Attempts = append(plan.Attempts, RecoveryAttempt{
				Nonce: nonce,
				Hash:  candidate.Hash,
				State: candidate.State,
			})
		} else {
			plan.Gaps = append(plan.Gaps, nonce)
		}
	}

	return plan, nil
}

func recoveryAttempts(entries []Entry, chain, network uint64) (map[uint64]Entry, uint64, error) {
	replaced := make(map[common.Hash]bool)

	for _, entry := range entries {
		if entry.ChainID == chain && entry.Nonce >= network && entry.Replaces != (common.Hash{}) {
			replaced[entry.Replaces] = true
		}
	}

	tips := make(map[uint64]Entry)

	head := network
	for _, entry := range entries {
		if entry.ChainID != chain || entry.Nonce < network || replaced[entry.Hash] {
			continue
		}

		if entry.Nonce == math.MaxUint64 {
			return nil, 0, ErrNonceExhausted
		}

		if _, exists := tips[entry.Nonce]; exists {
			return nil, 0, fmt.Errorf("%w: multiple recovery attempts at nonce %d", ErrNonceConflict, entry.Nonce)
		}

		tips[entry.Nonce] = entry
		head = max(head, entry.Nonce+1)
	}

	return tips, head, nil
}
