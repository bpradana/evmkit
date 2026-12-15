package evmkit

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/big"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
)

// Pending loads the original journaled transaction associated with a key.
func (w *Wallet) Pending(ctx context.Context, key string) (*Pending, error) {
	if w.c.cfg.Mode != "live" {
		return nil, ErrReadOnly
	}

	if w.signer == nil {
		return nil, ErrNoSigner
	}

	if key == "" {
		return nil, ErrMissingKey
	}

	ctx, done, err := w.c.activity(ctx)
	if err != nil {
		return nil, err
	}
	defer done()

	entry, found, err := w.c.journal.ByKey(ctx, w.Address(), key)
	if err != nil {
		return nil, journalError(err)
	}

	if !found {
		return nil, ErrNotFound
	}

	return w.fromEntry(entry)
}

func (w *Wallet) entry(tx *types.Transaction, payload common.Hash, key string) (Entry, error) {
	raw, err := tx.MarshalBinary()

	return Entry{
		ChainID:   w.c.ChainID(),
		From:      w.Address(),
		Key:       key,
		Hash:      tx.Hash(),
		Nonce:     tx.Nonce(),
		Signed:    raw,
		Payload:   payload,
		State:     EntryPrepared,
		CreatedAt: time.Now(),
	}, err
}

func (w *Wallet) fromEntry(e Entry) (*Pending, error) {
	p := &Pending{
		w:     w,
		entry: e,
	}

	p.tx = new(types.Transaction)
	if err := p.tx.UnmarshalBinary(e.Signed); err != nil {
		p.tx = nil
		return p, journalError(err)
	}

	chain := new(big.Int).SetUint64(w.c.ChainID())

	from, err := types.Sender(types.LatestSignerForChainID(chain), p.tx)
	if err != nil || p.tx.Hash() != e.Hash || e.ChainID != w.c.ChainID() || p.tx.Nonce() != e.Nonce || from != e.From || w.signer != nil && from != w.Address() {
		p.tx = nil
		return p, journalError(errors.New("journal entry does not match signed transaction"))
	}

	return p, nil
}

func journalError(err error) error {
	return errors.Join(ErrJournal, err)
}

func (w *Wallet) persist(ctx context.Context, s *accountState, e Entry, broadcast bool) error {
	if err := w.c.journal.Put(ctx, e); err != nil {
		s.blocked = &e
		s.blockedBroadcast = broadcast

		return journalError(err)
	}

	return nil
}

func (w *Wallet) flushBlocked(ctx context.Context, s *accountState, broadcast bool) error {
	if s.blocked == nil {
		return nil
	}

	e := *s.blocked
	if err := w.c.journal.Put(ctx, e); err != nil {
		return journalError(err)
	}

	if s.blockedBroadcast {
		if !broadcast {
			return journalError(errors.New("a previously signed send still requires repair"))
		}

		p, err := w.fromEntry(e)
		if err != nil {
			return err
		}

		if err = w.broadcast(ctx, p, false); err != nil && !errors.Is(err, ErrNonceTooLow) {
			return err
		}
	}

	s.blocked = nil

	return nil
}

// SendRaw journals and broadcasts already-signed bytes for this wallet.
func (w *Wallet) SendRaw(ctx context.Context, tx *types.Transaction) (*Pending, error) {
	if w.signer == nil {
		return nil, ErrNoSigner
	}

	return submission(w.sendRaw(ctx, tx, w.Address()))
}

func (w *Wallet) sendRaw(ctx context.Context, tx *types.Transaction, from common.Address) *Pending {
	p := &Pending{
		w: w,
	}
	if w.c.cfg.Mode != "live" {
		p.err = ErrReadOnly
		return p
	}

	if tx == nil {
		p.err = fmt.Errorf("%w: signed transaction is nil", ErrMissingTransaction)
		return p
	}

	chain := new(big.Int).SetUint64(w.c.ChainID())
	if tx.ChainId().Cmp(chain) != 0 {
		p.err = ErrWrongChain
		return p
	}

	sender, err := types.Sender(types.LatestSignerForChainID(chain), tx)
	if err != nil || sender != from {
		p.err = fmt.Errorf("%w: raw transaction sender does not match wallet", ErrSignerMismatch)
		return p
	}

	if err = w.c.checkFeeCap(tx.GasFeeCap()); err != nil {
		p.err = err
		return p
	}

	ctx, done, err := w.c.activity(ctx)
	if err != nil {
		p.err = err
		return p
	}
	defer done()

	p.tx = tx
	if w.c.store != nil {
		return w.sendStoredRaw(ctx, p, from)
	}

	state := w.c.account(from)
	if err = state.lock(ctx); err != nil {
		p.err = err
		return p
	}
	defer state.unlock()

	if err = state.checkTransaction(ctx, nil); err != nil {
		p.err = err
		return p
	}

	if err = w.flushBlocked(ctx, state, true); err != nil {
		p.err = err
		return p
	}

	p.entry, err = w.entry(tx, common.Hash{}, "")

	p.entry.From = from
	if err == nil {
		open, lookup := w.c.journal.Open(ctx, from)
		if lookup != nil {
			err = journalError(lookup)
		}

		for _, existing := range open {
			if existing.Hash == p.entry.Hash {
				p.entry = existing
				break
			}
		}
	}

	if err == nil {
		err = w.persist(ctx, state, p.entry, true)
	}

	if err == nil && tx.Nonce() < math.MaxUint64 {
		state.next = max(state.next, tx.Nonce()+1)
	}

	if err == nil {
		err = w.broadcast(ctx, p, false)
	}

	p.err = err

	return p
}

func (w *Wallet) sendStoredRaw(ctx context.Context, p *Pending, from common.Address) *Pending {
	if p.tx.Type() == types.BlobTxType {
		if _, err := encodeBlobSidecar(p.tx); err != nil {
			return failed(err)
		}

		if err := w.c.checkFeeCap(p.tx.BlobGasFeeCap()); err != nil {
			return failed(err)
		}
	}

	entry, err := w.entry(p.tx, common.Hash{}, "")
	if err != nil {
		return failed(err)
	}

	entry.From = from

	var exact Entry

	e, err := w.c.store.Update(ctx, from, func(account AccountStore) (Entry, error) {
		entries, err := account.ByNonce(ctx, entry.Nonce)
		if err != nil {
			return Entry{}, journalError(err)
		}

		for _, existing := range entries {
			if existing.Hash == entry.Hash {
				exact = existing
				return Entry{}, nil
			}
		}

		if len(entries) != 0 {
			return Entry{}, ErrNonceConflict
		}

		network, err := w.c.Nonce(ctx, from)
		if err != nil {
			return Entry{}, err
		}

		if _, err = w.storeNonce(ctx, account, network, txOptions{
			nonce: &entry.Nonce,
		}); err != nil {
			return Entry{}, err
		}

		return entry, nil
	})
	if err != nil {
		if errors.Is(err, ErrCommitUnknown) {
			p.entry, p.err = e, err
			return p
		}

		return failed(err)
	}

	if exact.Hash != (common.Hash{}) {
		if exact.State == EntryFinal || exact.State == EntrySuperseded {
			known, err := w.fromEntry(exact)
			known.err = err

			return known
		}

		e = exact
	}

	known, err := w.fromEntry(e)
	if err != nil {
		return failed(err)
	}

	known.err = w.broadcast(ctx, known, false)

	return known
}

func (w *Wallet) broadcast(ctx context.Context, p *Pending, all bool) error {
	method := "eth_sendRawTransaction"

	var hash common.Hash

	err := error(nil)
	if !all {
		err = w.c.RPC().CallContext(ctx, &hash, method, hexutil.Encode(p.entry.Signed))
		if err == nil && hash != p.tx.Hash() {
			err = ErrUnavailable
		}
	} else {
		var failures []error

		for _, ep := range w.c.endpoints {
			if !ep.verified.Load() {
				if err := w.c.verifyEndpoint(ctx, ep, w.c.ChainID()); err != nil {
					failures = append(failures, err)
					continue
				}
			}

			resp, err := w.c.attempt(ctx, ep, &Request{
				Method: method,
				Params: []any{hexutil.Encode(p.entry.Signed)},
			})

			var returned common.Hash
			if errors.Is(err, errAlreadyKnown) || err == nil && jsonHash(resp, &returned) && returned == p.tx.Hash() {
				hash = p.tx.Hash()
				continue
			}

			if err == nil {
				err = ErrUnavailable
			}

			failures = append(failures, err)
		}

		if hash != p.tx.Hash() {
			err = errors.Join(failures...)
		}
	}

	switch {
	case err == nil, errors.Is(err, errAlreadyKnown):
		if w.c.hooks.OnSend != nil {
			w.c.hooks.OnSend(TxInfo{
				p.tx,
				true,
				p.tx.Hash(),
			})
		}

		if w.c.logger != nil {
			w.c.logger.Info("evmkit transaction sent", "hash", p.tx.Hash())
		}

		if w.c.store != nil {
			entry := p.entry

			entry.State = EntryBroadcast
			if err := w.c.store.Put(ctx, entry); err != nil {
				return errors.Join(ErrBroadcastAcknowledged, journalError(err))
			}
		}

		return nil
	case errors.Is(err, ErrNonceTooLow):
		if _, lookup := w.c.Receipt(ctx, p.tx.Hash()); lookup == nil {
			return nil
		}

		return err
	case IsRetryable(err), ctx.Err() != nil, errors.Is(err, ErrClosed), errors.Is(err, ErrInvalidRPCResponse), errors.Is(err, ErrBroadcastUnknown):
		if w.c.store != nil && ctx.Err() == nil {
			entry := p.entry

			entry.State = EntryBroadcastUnknown
			if track := w.c.store.Put(ctx, entry); track != nil {
				err = errors.Join(err, journalError(track))
			}
		}

		return errors.Join(ErrBroadcastUnknown, err)
	default:
		return err
	}
}

func jsonHash(resp *Response, hash *common.Hash) bool {
	return resp != nil && hash.UnmarshalJSON(resp.Result) == nil
}

func (w *Wallet) prepareStored(ctx context.Context, from common.Address, identity common.Hash, o txOptions, broadcast bool, build func(uint64) (*types.Transaction, error)) *Pending {
	network, err := w.c.Nonce(ctx, from)
	if err != nil {
		return failed(err)
	}

	var (
		existing Entry
		signed   *types.Transaction
	)

	e, err := w.c.store.Update(ctx, from, func(account AccountStore) (Entry, error) {
		if o.key != "" {
			found, ok, err := account.ByKey(ctx, o.key)
			if err != nil {
				return Entry{}, journalError(err)
			}

			if ok {
				if found.Payload != identity {
					return Entry{}, ErrKeyReused
				}

				existing = found

				return Entry{}, nil
			}
		}

		nonce, err := w.storeNonce(ctx, account, network, o)
		if err != nil {
			return Entry{}, err
		}

		tx, err := build(nonce)
		if err != nil {
			return Entry{}, err
		}

		signed = tx

		return w.entry(tx, identity, o.key)
	})
	if err != nil {
		if errors.Is(err, ErrCommitUnknown) && e.Hash != (common.Hash{}) {
			p, decodeErr := w.fromEntry(e)
			p.err = errors.Join(err, decodeErr)

			return p
		}

		return failed(err)
	}

	if existing.Hash != (common.Hash{}) {
		return w.resume(ctx, existing, broadcast, o.all)
	}

	p := &Pending{
		w:     w,
		tx:    signed,
		entry: e,
	}

	if broadcast {
		p.err = w.broadcast(ctx, p, o.all)
	}

	return p
}

func (w *Wallet) resume(ctx context.Context, e Entry, broadcast, all bool) *Pending {
	p, err := w.fromEntry(e)
	if err != nil {
		return failed(err)
	}

	if !broadcast || e.State == EntryFinal || e.State == EntrySuperseded {
		return p
	}

	entries, err := p.candidates(ctx)
	if err != nil {
		p.err = err
		return p
	}

	active, err := w.fromEntry(entries[len(entries)-1])
	if err == nil {
		err = w.broadcast(ctx, active, all)
	}

	p.err = err

	return p
}

// PendingByHash recovers an attempt by nonce and hash, including finalized
// attempts. CommitError carries both values when a store commit is uncertain.
func (w *Wallet) PendingByHash(ctx context.Context, nonce uint64, hash common.Hash) (*Pending, error) {
	if w.c.cfg.Mode != "live" {
		return nil, ErrReadOnly
	}

	if w.signer == nil {
		return nil, ErrNoSigner
	}

	ctx, done, err := w.c.activity(ctx)
	if err != nil {
		return nil, err
	}
	defer done()

	history, ok := w.c.journal.(JournalHistory)
	if !ok {
		return nil, ErrNotFound
	}

	var entries []Entry

	if w.c.store != nil {
		_, err = w.c.store.Update(ctx, w.Address(), func(account AccountStore) (Entry, error) {
			entries, err = account.ByNonce(ctx, nonce)
			return Entry{}, err
		})
	} else {
		entries, err = history.ByNonce(ctx, w.Address(), nonce)
	}

	if err != nil {
		return nil, journalError(err)
	}

	for _, e := range entries {
		if e.Hash == hash && e.ChainID == w.c.ChainID() {
			return w.fromEntry(e)
		}
	}

	return nil, ErrNotFound
}

func (w *Wallet) recoverAfterPreflight(ctx context.Context, from common.Address, identity common.Hash, o txOptions, broadcast bool, failure error) *Pending {
	var existing Entry

	_, err := w.c.store.Update(ctx, from, func(account AccountStore) (Entry, error) {
		e, found, err := account.ByKey(ctx, o.key)
		if err != nil {
			return Entry{}, journalError(err)
		}

		if found {
			existing = e
		}

		return Entry{}, nil
	})
	if err != nil {
		return failed(errors.Join(failure, err))
	}

	if existing.Hash == (common.Hash{}) {
		return failed(failure)
	}

	if existing.Payload != identity {
		return failed(ErrKeyReused)
	}

	return w.resume(ctx, existing, broadcast, o.all)
}
