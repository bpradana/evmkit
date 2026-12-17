package evmkit

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"math/big"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

// Tx describes a transaction. Use Wallet.DeployCode for contract creation.
type Tx struct {
	To             common.Address
	Value          *big.Int
	Data           []byte
	Gas            uint64
	MaxFee         *big.Int
	MaxPriorityFee *big.Int
	GasPrice       *big.Int
	AccessList     types.AccessList
	// AuthorizationList selects EIP-7702 when populated.
	AuthorizationList []types.SetCodeAuthorization
	// BlobSidecar selects EIP-4844 and supplies its blob data and proofs.
	BlobSidecar *types.BlobTxSidecar
	// MaxFeePerBlobGas defaults to twice the current blob base fee.
	MaxFeePerBlobGas *big.Int
}

// SimResult contains the return data and estimated gas from simulation.
type SimResult struct {
	Data    []byte
	GasUsed uint64
}

// Cost estimates the network fee in wei using the transaction fee caps.
type Cost struct {
	Gas       uint64
	Execution *big.Int
	Blob      *big.Int
	L1        *big.Int
	Total     *big.Int
}

// Wallet shares RPC connections and nonce coordination with its Client.
type Wallet struct {
	c      *Client
	signer Signer
}
type accountState struct {
	gate chan struct{}
}

func (c *Client) account(from common.Address) *accountState {
	if value, ok := c.accounts.Load(from); ok {
		return value.(*accountState)
	}

	value, _ := c.accounts.LoadOrStore(from, &accountState{
		gate: make(chan struct{}, 1),
	})

	return value.(*accountState)
}

func (a *accountState) lock(ctx context.Context) error {
	select {
	case a.gate <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (a *accountState) unlock() {
	<-a.gate
}

// WithSigner creates a wallet backed by this client's shared state.
func (c *Client) WithSigner(s Signer) *Wallet {
	if _, memory := c.store.(*MemoryJournal); s != nil && c.cfg.Mode == "live" && memory {
		c.volatileStoreWarning.Do(func() {
			logger := c.logger
			if logger == nil {
				logger = slog.Default()
			}

			logger.Warn("evmkit transaction journal is in memory and is lost on restart", "chain_id", c.ChainID())
		})
	}

	return &Wallet{
		c:      c,
		signer: s,
	}
}

// Client returns the connection shared by the wallet.
func (w *Wallet) Client() *Client {
	return w.c
}

// Address returns the signer's account.
func (w *Wallet) Address() common.Address {
	if w.signer == nil {
		return common.Address{}
	}

	return w.signer.Address()
}

type txOptions struct {
	key             string
	nonce           *uint64
	gas             GasStrategy
	legacy          bool
	noEstimate      bool
	noSimulate      bool
	checkSimulation func([]byte) error
	all             bool
	matchNonce      *uint64
	delegate        *common.Address
}

// TxOption changes policy for one transaction.
type TxOption func(*txOptions)

// Key identifies one logical payment in the journal.
func Key(key string) TxOption {
	return func(o *txOptions) {
		o.key = key
	}
}

// Nonce supplies an explicit nonce. The caller coordinates manual allocations.
func Nonce(n uint64) TxOption {
	return func(o *txOptions) {
		o.nonce = &n
	}
}

// Delegate signs a self-sponsored EIP-7702 authorization after nonce allocation.
// A zero address revokes delegation. Use a stable Key to retry the intent.
func Delegate(address common.Address) TxOption {
	return func(o *txOptions) {
		o.delegate = &address
	}
}

// GasStrategyFor selects a custom fee strategy for one transaction.
func GasStrategyFor(g GasStrategy) TxOption {
	return func(o *txOptions) {
		o.gas = g
	}
}

// Legacy requests legacy or EIP-2930 fees.
func Legacy() TxOption {
	return func(o *txOptions) {
		o.legacy = true
	}
}

// NoEstimate requires the transaction to supply a gas limit.
func NoEstimate() TxOption {
	return func(o *txOptions) {
		o.noEstimate = true
	}
}

// NoSimulate skips preflight simulation for a live send.
func NoSimulate() TxOption {
	return func(o *txOptions) {
		o.noSimulate = true
	}
}

// ValidateSimulation checks the return bytes when simulation is enabled.
// A failed check aborts preparation before any nonce is committed.
func ValidateSimulation(check func([]byte) error) TxOption {
	return func(o *txOptions) {
		o.checkSimulation = check
	}
}

// BroadcastAll sends the same signed bytes to every configured RPC.
func BroadcastAll() TxOption {
	return func(o *txOptions) {
		o.all = true
	}
}

func options(opts []TxOption) txOptions {
	var o txOptions
	for _, opt := range opts {
		opt(&o)
	}

	return o
}

// Send validates, signs, persists and broadcasts a transaction. It returns a
// handle alongside an error when a signed attempt exists. Recover that attempt
// before retrying an operation with an uncertain outcome.
func (w *Wallet) Send(ctx context.Context, tx Tx, opts ...TxOption) (*Pending, error) {
	return submission(w.submit(ctx, tx, false, true, options(opts)))
}

func submission(p *Pending) (*Pending, error) {
	if p.tx == nil {
		return nil, p.err
	}

	return p, recoverableError(p, p.err)
}

func recoverableError(p *Pending, err error) error {
	if p == nil || p.tx == nil || err == nil {
		return err
	}

	var existing *SubmissionError
	if errors.As(err, &existing) {
		return err
	}

	return &SubmissionError{
		Attempt: p,
		Cause:   err,
	}
}

// SendAndWait submits a transaction and waits using the client's confirmations.
func (w *Wallet) SendAndWait(ctx context.Context, tx Tx, opts ...TxOption) (*Receipt, error) {
	p, err := w.Send(ctx, tx, opts...)
	if p == nil {
		return nil, err
	}

	var receipt *Receipt
	if err == nil {
		receipt, err = p.Wait(ctx)
	}

	if err != nil {
		err = &TransactionError{
			Hash:  p.tx.Hash(),
			Nonce: p.tx.Nonce(),
			Cause: recoverableError(p, err),
		}
	}

	return receipt, err
}

// DeployCode submits contract initialization code, including any ABI-encoded
// constructor arguments already appended by the caller.
func (w *Wallet) DeployCode(ctx context.Context, initCode []byte, opts ...TxOption) (*Pending, error) {
	if w.c.cfg.Mode == "read_only" {
		return nil, ErrReadOnly
	}

	if len(initCode) == 0 {
		return nil, ErrMissingBytecode
	}

	return submission(w.submit(ctx, Tx{
		Data: append([]byte(nil), initCode...),
	}, true, true, options(opts)))
}

// Prepare signs and journals a transaction without broadcasting it.
func (w *Wallet) Prepare(ctx context.Context, tx Tx, opts ...TxOption) (*types.Transaction, error) {
	p := w.submit(ctx, tx, false, false, options(opts))
	if p.err != nil {
		return nil, recoverableError(p, p.err)
	}

	return p.tx, p.err
}

func (w *Wallet) submit(ctx context.Context, tx Tx, deploy, broadcast bool, o txOptions) *Pending {
	p := &Pending{
		w: w,
	}

	fail := func(err error) *Pending {
		p.err = err
		return p
	}
	if w.c.cfg.Mode == "read_only" {
		return fail(ErrReadOnly)
	}

	if w.signer == nil {
		return fail(ErrNoSigner)
	}

	if w.c.requireKeys && w.c.cfg.Mode == "live" && strings.TrimSpace(o.key) == "" {
		return fail(ErrMissingKey)
	}

	if err := validateTx(tx, deploy); err != nil {
		return fail(err)
	}

	ctx, done, err := w.c.activity(ctx)
	if err != nil {
		return fail(err)
	}
	defer done()

	from := w.Address()

	state := w.c.account(from)
	if err = state.lock(ctx); err != nil {
		return fail(err)
	}
	defer state.unlock()

	dry := w.c.cfg.Mode == "dry_run"

	if o.delegate != nil && (deploy || tx.isTyped() || tx.MaxFeePerBlobGas != nil || tx.GasPrice != nil || o.legacy) {
		return fail(ErrInvalidTypedTx)
	}

	identity, err := payloadID(tx, deploy, o.delegate)
	if err != nil {
		return fail(err)
	}

	if !dry && o.key != "" {
		e, found, err := w.c.store.ByKey(ctx, from, o.key)
		if err != nil {
			return fail(journalError(err))
		}

		if found {
			if e.ChainID != w.c.ChainID() || e.Payload != identity {
				return fail(ErrKeyReused)
			}

			return w.resume(ctx, e, broadcast, o.all)
		}
	}

	var (
		call    Call
		gas     uint64
		fees    Fees
		balance *big.Int
	)

	preflight := func() error {
		tx, err = w.typedFields(ctx, tx, o)
		if err != nil {
			return err
		}

		call = txCall(from, tx, deploy)
		if dry || *w.c.cfg.Simulate && !o.noSimulate {
			output, err := w.simulate(ctx, call)
			if err != nil {
				return err
			}

			if o.checkSimulation != nil {
				if err := o.checkSimulation(output); err != nil {
					return err
				}
			}
		}

		gas, err = w.gasLimit(ctx, tx, call, o)
		if err != nil {
			return err
		}

		fees, err = w.c.fees(ctx, tx, o)
		if err == nil && tx.isTyped() && fees.GasPrice != nil {
			return ErrInvalidTypedTx
		}

		return err
	}

	build := func(nonce uint64) (*types.Transaction, error) {
		if o.matchNonce != nil && *o.matchNonce != nonce {
			return nil, ErrNonceMismatch
		}

		if o.delegate != nil {
			auth, err := w.SignSetCodeAuthorization(ctx, *o.delegate, nonce+1)
			if err != nil {
				return nil, err
			}

			tx.AuthorizationList = []types.SetCodeAuthorization{auth}

			if err := preflight(); err != nil {
				return nil, err
			}
		}

		if err := w.validateAuthorizations(tx.AuthorizationList, nonce); err != nil {
			return nil, err
		}

		unsigned := w.transaction(tx, call.To, gas, fees, nonce)

		cost, err := w.cost(ctx, unsigned)
		if err != nil {
			return nil, err
		}

		if dry {
			balance, err = w.pendingBalance(ctx, from)
			if err != nil {
				return nil, err
			}
		}

		if needed := new(big.Int).Add(cost.Total, unsigned.Value()); balance.Cmp(needed) < 0 {
			return nil, fmt.Errorf("%w: balance %s wei, need %s wei", ErrInsufficientFunds, balance, needed)
		}

		return w.signTx(ctx, unsigned)
	}

	if o.delegate == nil {
		err = preflight()
	}

	if err == nil && !dry {
		// Balance is advisory and independent of the nonce allocated by the store.
		balance, err = w.pendingBalance(ctx, from)
	}

	if err != nil {
		if !dry && o.key != "" {
			return w.recoverAfterPreflight(ctx, from, identity, o, broadcast, err)
		}

		return fail(err)
	}

	if !dry {
		p = w.prepareStored(ctx, from, identity, o, broadcast, build)
		if p.err != nil && (!errors.Is(p.err, ErrUnderpriced) || errors.Is(p.err, ErrBroadcastUnknown) || errors.Is(p.err, ErrJournal)) {
			return p
		}

		return w.bumpUnderpriced(ctx, p, o.all)
	}

	var nonce uint64
	if o.nonce == nil {
		nonce, err = w.c.Nonce(ctx, from)
		if err != nil {
			return fail(err)
		}
	} else {
		nonce = *o.nonce
	}

	if nonce == math.MaxUint64 {
		return fail(ErrNonceExhausted)
	}

	p.tx, err = build(nonce)
	if err != nil {
		return fail(err)
	}

	p.dry = true
	if w.c.logger != nil {
		w.c.logger.Info("evmkit dry-run transaction signed", "hash", p.tx.Hash())
	}

	return p
}

func (w *Wallet) pendingBalance(ctx context.Context, from common.Address) (*big.Int, error) {
	balance, err := w.c.Balance(ctx, from, PendingBlock)
	if isPendingUnsupported(err) {
		return w.c.Balance(ctx, from)
	}

	return balance, err
}

func (w *Wallet) bumpUnderpriced(ctx context.Context, p *Pending, all bool) *Pending {
	for i := 0; errors.Is(p.err, ErrUnderpriced) && !errors.Is(p.err, ErrBroadcastUnknown) && i < w.c.cfg.Gas.MaxBumps; i++ {
		next, err := p.replaceLocked(ctx, false, bumpOptions{
			percent: w.c.cfg.Gas.FeeBump,
			all:     all,
		})
		if next != nil {
			p = next
		}

		p.err = err
	}

	return p
}
