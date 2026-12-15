package evmkit

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"

	"github.com/ethereum/go-ethereum/common"
)

func (s *accountState) checkTransaction(ctx context.Context, requested *sql.Tx) error {
	if s.preparing == nil || s.preparing == requested {
		return nil
	}

	var value int

	err := s.preparing.QueryRowContext(ctx, "SELECT 1").Scan(&value)
	switch {
	case errors.Is(err, sql.ErrTxDone):
		s.preparing = nil
		s.initialized = false
		s.next = 0

		return nil
	case err != nil:
		return journalError(err)
	default:
		return journalError(errors.New("an earlier Prepare SQL transaction must commit or roll back"))
	}
}

func (w *Wallet) reserve(ctx context.Context, s *accountState, from common.Address, o txOptions, dry, repair bool) (uint64, bool, error) {
	if o.nonce != nil {
		if *o.nonce == math.MaxUint64 {
			return 0, false, ErrNonceExhausted
		}

		return *o.nonce, false, nil
	}

	if dry {
		n, err := w.c.Nonce(ctx, from)
		return max(n, s.next), false, err
	}

	if w.c.nonce != nil {
		n, err := w.c.nonce.Next(ctx, from)
		if err == nil && n == math.MaxUint64 {
			w.c.nonce.Done(from, n, false)
			return 0, false, ErrNonceExhausted
		}

		return n, err == nil, err
	}

	if !s.initialized && s.preparing == nil {
		if err := w.resync(ctx, s, from, repair, false, o.sqlTx); err != nil {
			return 0, false, err
		}
	}

	if s.next == math.MaxUint64 {
		return 0, false, ErrNonceExhausted
	}

	return s.next, false, nil
}

func (w *Wallet) resync(ctx context.Context, s *accountState, from common.Address, repair, fill bool, tx *sql.Tx) error {
	n, err := w.c.Nonce(ctx, from)
	if err != nil {
		return err
	}

	var open []Entry
	if tx != nil {
		open, err = w.c.journal.(TransactionalJournal).OpenInTx(ctx, tx, from)
	} else {
		open, err = w.c.journal.Open(ctx, from)
	}

	if err != nil {
		return journalError(err)
	}

	entries, next, err := recoveryAttempts(open, w.c.ChainID(), n)
	if err != nil {
		return err
	}

	next = max(next, s.next)

	if next-n > 1024 {
		return fmt.Errorf("%w: journal nonce span exceeds 1024; repair manually", ErrJournal)
	}

	for nonce := n; nonce < next; nonce++ {
		if e, ok := entries[nonce]; ok {
			p, err := w.fromEntry(e)
			if err != nil {
				return err
			}

			if repair {
				if err = w.broadcast(ctx, p, false); err != nil && !errors.Is(err, ErrNonceTooLow) {
					return err
				}
			}

			continue
		}

		if !fill {
			return fmt.Errorf("%w: nonce %d is missing below journal head %d", ErrNonceConflict, nonce, next)
		}

		if err = w.fillGap(ctx, s, from, nonce); err != nil {
			return fmt.Errorf("evmkit: fill nonce %d: %w", nonce, err)
		}
	}

	s.next = max(s.next, next)
	s.initialized = repair || len(entries) == 0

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

	if w.c.nonce != nil {
		return ErrCustomNonceManager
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

	if err = state.checkTransaction(ctx, nil); err != nil {
		return err
	}

	if err = w.flushBlocked(ctx, state, true); err != nil {
		return err
	}

	return w.resync(ctx, state, from, true, fill, nil)
}

func (w *Wallet) fillGap(ctx context.Context, state *accountState, from common.Address, nonce uint64) error {
	tx := Tx{
		To:  from,
		Gas: 21_000,
	}

	fees, err := w.c.fees(ctx, tx, txOptions{})
	if err != nil {
		return err
	}

	build := func() (Entry, error) {
		signed, err := w.signTx(ctx, w.transaction(tx, &from, tx.Gas, fees, nonce))
		if err != nil {
			return Entry{}, err
		}

		entry, err := w.entry(signed, common.Hash{}, "")
		entry.Cancellation = true

		return entry, err
	}

	var entry Entry
	if w.c.store != nil {
		entry, err = w.c.store.Update(ctx, from, func(account AccountStore) (Entry, error) {
			entries, err := account.ByNonce(ctx, nonce)
			if err != nil {
				return Entry{}, journalError(err)
			}

			if len(entries) != 0 {
				return Entry{}, ErrNonceConflict
			}

			network, err := w.c.Nonce(ctx, from)
			if err != nil {
				return Entry{}, err
			}

			if nonce < network {
				return Entry{}, ErrNonceTooLow
			}

			return build()
		})
	} else {
		entry, err = build()
		if err == nil {
			err = w.persist(ctx, state, entry, true)
		}
	}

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

	entries, err := c.journal.Open(ctx, from)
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
