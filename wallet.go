package evmkit

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

// Tx describes a transaction. Use Wallet.Deploy for contract creation.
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
	gate             chan struct{}
	next             uint64
	initialized      bool
	blocked          *Entry
	blockedBroadcast bool
	preparing        *sql.Tx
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
	sqlTx           *sql.Tx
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

// InTx stores a prepared transaction within an application's SQL transaction.
// Commit before sending the signed bytes. InTx is valid only on Prepare.
func InTx(tx *sql.Tx) TxOption {
	return func(o *txOptions) {
		o.sqlTx = tx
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

	return p, p.err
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
			Cause: err,
		}
	}

	return receipt, err
}

// Deploy submits bytecode with optional pre-encoded ABI constructor arguments.
//
// Deprecated: use DeployCode to pass initialization code and transaction options
// separately, or contract.Deploy to encode ABI constructor arguments.
func (w *Wallet) Deploy(ctx context.Context, bytecode []byte, args ...any) (*Pending, error) {
	if w.c.cfg.Mode == "read_only" {
		return nil, ErrReadOnly
	}

	if len(bytecode) == 0 {
		return nil, ErrMissingBytecode
	}

	data := append([]byte(nil), bytecode...)

	var opts []TxOption

	for _, arg := range args {
		switch value := arg.(type) {
		case []byte:
			data = append(data, value...)
		case TxOption:
			opts = append(opts, value)
		default:
			return nil, ErrInvalidConstructorArgs
		}
	}

	return w.DeployCode(ctx, data, opts...)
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
		return nil, p.err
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

	var inTx TransactionalJournal

	if o.sqlTx != nil {
		var ok bool

		inTx, ok = w.c.journal.(TransactionalJournal)
		if broadcast || dry || !ok || w.c.nonce != nil || w.c.store != nil {
			return fail(ErrInvalidJournalTransaction)
		}
	}

	if !dry {
		if err = state.checkTransaction(ctx, o.sqlTx); err != nil {
			return fail(err)
		}
	}

	if o.delegate != nil && (deploy || tx.isTyped() || tx.MaxFeePerBlobGas != nil || tx.GasPrice != nil || o.legacy) {
		return fail(ErrInvalidTypedTx)
	}

	identity, err := payloadID(tx, deploy, o.delegate)
	if err != nil {
		return fail(err)
	}

	if !dry && w.c.store == nil {
		if err = w.flushBlocked(ctx, state, broadcast); err != nil {
			return fail(err)
		}
	}

	if !dry && o.key != "" {
		var (
			e     Entry
			found bool
		)

		if inTx != nil {
			e, found, err = inTx.ByKeyInTx(ctx, o.sqlTx, from, o.key)
		} else {
			e, found, err = w.c.journal.ByKey(ctx, from, o.key)
		}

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
		call Call
		gas  uint64
		fees Fees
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

		balance, err := w.c.Balance(ctx, from, PendingBlock)
		if isPendingUnsupported(err) {
			balance, err = w.c.Balance(ctx, from)
		}

		if err != nil {
			return nil, err
		}

		if needed := new(big.Int).Add(cost.Total, unsigned.Value()); balance.Cmp(needed) < 0 {
			return nil, fmt.Errorf("%w: balance %s wei, need %s wei", ErrInsufficientFunds, balance, needed)
		}

		return w.signTx(ctx, unsigned)
	}

	if o.delegate == nil {
		if err := preflight(); err != nil {
			if !dry && w.c.store != nil && o.key != "" {
				return w.recoverAfterPreflight(ctx, from, identity, o, broadcast, err)
			}

			return fail(err)
		}
	}

	if !dry && w.c.store != nil {
		p = w.prepareStored(ctx, from, identity, o, broadcast, build)
		if p.err != nil && (!errors.Is(p.err, ErrUnderpriced) || errors.Is(p.err, ErrBroadcastUnknown) || errors.Is(p.err, ErrJournal)) {
			return p
		}

		return w.bumpUnderpriced(ctx, p, state, o.all)
	}

	nonce, managed, err := w.reserve(ctx, state, from, o, dry, false)
	if err != nil {
		return fail(err)
	}

	p.tx, err = build(nonce)
	if managed {
		signed := err == nil
		defer func() {
			w.c.nonce.Done(from, nonce, signed)
		}()
	}

	if err != nil {
		return fail(err)
	}

	if dry {
		p.dry = true
		if w.c.logger != nil {
			w.c.logger.Info("evmkit dry-run transaction signed", "hash", p.tx.Hash())
		}

		return p
	}

	if nonce >= state.next {
		state.next = nonce + 1
	}

	p.entry, err = w.entry(p.tx, identity, o.key)
	if err != nil {
		return fail(err)
	}

	if inTx != nil {
		state.preparing = o.sqlTx
		if err = inTx.PutInTx(ctx, o.sqlTx, p.entry); err != nil {
			return fail(journalError(err))
		}

		return p
	}

	if err = w.persist(ctx, state, p.entry, broadcast); err != nil {
		return fail(err)
	}

	if broadcast {
		if w.c.cfg.Journal == "memory" && !w.c.chain.Testnet && w.c.logger != nil {
			w.c.warnMemory.Do(func() {
				w.c.logger.Warn("send journal is in memory; a crash during Send can cause a duplicate payment if your app retries. See WithJournal.")
			})
		}

		p.err = w.broadcast(ctx, p, o.all)

		if len(tx.AuthorizationList) > 0 {
			state.initialized = false
		}

		return w.bumpUnderpriced(ctx, p, state, o.all)
	}

	return p
}

func (w *Wallet) bumpUnderpriced(ctx context.Context, p *Pending, state *accountState, all bool) *Pending {
	for i := 0; errors.Is(p.err, ErrUnderpriced) && !errors.Is(p.err, ErrBroadcastUnknown) && i < w.c.cfg.Gas.MaxBumps; i++ {
		next, err := p.replaceLocked(ctx, state, false, bumpOptions{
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
