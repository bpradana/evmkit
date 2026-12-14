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
			return 0, false, errors.New("evmkit: nonce exhausted")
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
			return 0, false, errors.New("evmkit: nonce exhausted")
		}

		return n, err == nil, err
	}

	if !s.initialized && s.preparing == nil {
		if err := w.resync(ctx, s, from, repair, o.sqlTx); err != nil {
			return 0, false, err
		}
	}

	if s.next == math.MaxUint64 {
		return 0, false, errors.New("evmkit: nonce exhausted")
	}

	return s.next, false, nil
}

func (w *Wallet) resync(ctx context.Context, s *accountState, from common.Address, repair bool, tx *sql.Tx) error {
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

	entries := make(map[uint64]Entry)

	next := max(n, s.next)
	for _, e := range open {
		if e.ChainID != w.c.ChainID() || e.Nonce < n {
			continue
		}

		if e.Nonce == math.MaxUint64 {
			return errors.New("evmkit: journal nonce exhausted")
		}

		if old, ok := entries[e.Nonce]; !ok || old.CreatedAt.Before(e.CreatedAt) {
			entries[e.Nonce] = e
		}

		next = max(next, e.Nonce+1)
	}

	if next-n > 1024 {
		return errors.New("evmkit: journal nonce span exceeds 1024; repair manually")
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

		if !repair {
			return fmt.Errorf("evmkit: nonce %d is missing below journal head %d; call Wallet.Repair before preparing", nonce, next)
		}

		if err = w.fillGap(ctx, s, from, nonce); err != nil {
			return fmt.Errorf("evmkit: fill nonce %d: %w", nonce, err)
		}
	}

	s.next = max(s.next, next)
	s.initialized = repair || len(entries) == 0

	return nil
}

// Repair reconciles the default local allocator with a sender's journal. It
// resends existing signed bytes and fills journal gaps with zero-value self-transfers.
func (w *Wallet) Repair(ctx context.Context) error {
	if w.c.cfg.Mode != "live" {
		return ErrReadOnly
	}

	if w.signer == nil {
		return errors.New("evmkit: repair requires a signer")
	}

	if w.c.nonce != nil {
		return errors.New("evmkit: repair the custom nonce manager before resuming sends")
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

	return w.resync(ctx, state, from, true, nil)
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

	signed, err := w.signTx(ctx, w.transaction(tx, &from, tx.Gas, fees, nonce))
	if err != nil {
		return err
	}

	entry, err := w.entry(signed, common.Hash{}, "")
	if err != nil {
		return err
	}

	entry.Cancellation = true
	if err = w.persist(ctx, state, entry, true); err != nil {
		return err
	}

	return w.broadcast(ctx, &Pending{
		w:     w,
		tx:    signed,
		entry: entry,
	}, false)
}
