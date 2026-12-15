// Package tokens provides typed helpers for common EVM token standards.
package tokens

import (
	"bytes"
	"context"
	"errors"
	"iter"
	"math/big"
	"sync"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/contract"
	"github.com/bpradana/evmkit/units"
	"github.com/ethereum/go-ethereum/common"
)

const erc20ABI = `[
{"type":"function","name":"name","stateMutability":"view","inputs":[],"outputs":[{"type":"string"}]},
{"type":"function","name":"symbol","stateMutability":"view","inputs":[],"outputs":[{"type":"string"}]},
{"type":"function","name":"decimals","stateMutability":"view","inputs":[],"outputs":[{"type":"uint8"}]},
{"type":"function","name":"totalSupply","stateMutability":"view","inputs":[],"outputs":[{"type":"uint256"}]},
{"type":"function","name":"balanceOf","stateMutability":"view","inputs":[{"type":"address"}],"outputs":[{"type":"uint256"}]},
{"type":"function","name":"allowance","stateMutability":"view","inputs":[{"type":"address"},{"type":"address"}],"outputs":[{"type":"uint256"}]},
{"type":"function","name":"transfer","inputs":[{"type":"address"},{"type":"uint256"}],"outputs":[{"type":"bool"}]},
{"type":"function","name":"transferFrom","inputs":[{"type":"address"},{"type":"address"},{"type":"uint256"}],"outputs":[{"type":"bool"}]},
{"type":"function","name":"approve","inputs":[{"type":"address"},{"type":"uint256"}],"outputs":[{"type":"bool"}]},
{"type":"function","name":"nonces","stateMutability":"view","inputs":[{"type":"address"}],"outputs":[{"type":"uint256"}]},
{"type":"function","name":"DOMAIN_SEPARATOR","stateMutability":"view","inputs":[],"outputs":[{"type":"bytes32"}]},
{"type":"function","name":"permit","inputs":[{"type":"address"},{"type":"address"},{"type":"uint256"},{"type":"uint256"},{"type":"uint8"},{"type":"bytes32"},{"type":"bytes32"}],"outputs":[]},
{"type":"event","name":"Transfer","anonymous":false,"inputs":[{"name":"from","type":"address","indexed":true},{"name":"to","type":"address","indexed":true},{"name":"value","type":"uint256","indexed":false}]},
{"type":"event","name":"Approval","anonymous":false,"inputs":[{"name":"owner","type":"address","indexed":true},{"name":"spender","type":"address","indexed":true},{"name":"value","type":"uint256","indexed":false}]}
]`

// ERC20Reader provides typed ERC-20 reads.
type ERC20Reader struct {
	c        *contract.Contract
	chainID  uint64
	mu       sync.RWMutex
	decimals uint8
	cached   bool
}

// NewERC20 binds an ERC-20 token to a client.
func NewERC20(c *evmkit.Client, a common.Address) *ERC20Reader {
	return &ERC20Reader{
		c:       contract.MustFromABI(c, a, erc20ABI),
		chainID: c.ChainID(),
	}
}

// Address returns the token address.
func (r *ERC20Reader) Address() common.Address {
	return r.c.Address()
}

// Name reads the token name.
func (r *ERC20Reader) Name(ctx context.Context) (string, error) {
	return contract.Call[string](ctx, r.c, "name")
}

// AddName queues a Name read in the batch.
func (r *ERC20Reader) AddName(batch *evmkit.Multi) evmkit.MultiValue[string] {
	return contract.AddCall[string](batch, r.c, "name")
}

// Symbol reads the token symbol.
func (r *ERC20Reader) Symbol(ctx context.Context) (string, error) {
	return contract.Call[string](ctx, r.c, "symbol")
}

// AddSymbol queues a Symbol read in the batch.
func (r *ERC20Reader) AddSymbol(batch *evmkit.Multi) evmkit.MultiValue[string] {
	return contract.AddCall[string](batch, r.c, "symbol")
}

// BalanceOf reads an owner's raw balance.
func (r *ERC20Reader) BalanceOf(ctx context.Context, a common.Address) (*big.Int, error) {
	return contract.Call[*big.Int](ctx, r.c, "balanceOf", a)
}

// BalanceOfAmount reads the raw balance and its ERC-20 display metadata.
func (r *ERC20Reader) BalanceOfAmount(ctx context.Context, owner common.Address) (units.Amount, error) {
	value, err := r.BalanceOf(ctx, owner)
	if err != nil {
		return units.Amount{}, err
	}

	decimals, err := r.Decimals(ctx)
	if err != nil {
		return units.Amount{}, err
	}

	symbol, err := r.Symbol(ctx)
	if err != nil {
		return units.Amount{}, err
	}

	return units.Amount{
		Value:    value,
		Token:    r.Address(),
		ChainID:  r.chainID,
		Decimals: decimals,
		Symbol:   symbol,
	}, nil
}

// AddBalanceOf queues an owner's raw balance in a Multicall batch.
func (r *ERC20Reader) AddBalanceOf(batch *evmkit.Multi, owner common.Address) evmkit.MultiValue[*big.Int] {
	return contract.AddCall[*big.Int](batch, r.c, "balanceOf", owner)
}

// TotalSupply reads total minted units minus burned units.
func (r *ERC20Reader) TotalSupply(ctx context.Context) (*big.Int, error) {
	return contract.Call[*big.Int](ctx, r.c, "totalSupply")
}

// AddTotalSupply queues a TotalSupply read in the batch.
func (r *ERC20Reader) AddTotalSupply(batch *evmkit.Multi) evmkit.MultiValue[*big.Int] {
	return contract.AddCall[*big.Int](batch, r.c, "totalSupply")
}

// Allowance reads the spender's remaining allowance.
func (r *ERC20Reader) Allowance(ctx context.Context, owner, spender common.Address) (*big.Int, error) {
	return contract.Call[*big.Int](ctx, r.c, "allowance", owner, spender)
}

// AddAllowance queues a Allowance read in the batch.
func (r *ERC20Reader) AddAllowance(batch *evmkit.Multi, owner, spender common.Address) evmkit.MultiValue[*big.Int] {
	return contract.AddCall[*big.Int](batch, r.c, "allowance", owner, spender)
}

// Decimals reads and caches the token's number of decimal places.
func (r *ERC20Reader) Decimals(ctx context.Context) (uint8, error) {
	r.mu.RLock()
	decimals, cached := r.decimals, r.cached
	r.mu.RUnlock()

	if cached {
		return decimals, nil
	}

	value, err := contract.Call[uint8](ctx, r.c, "decimals")
	if err == nil {
		r.mu.Lock()
		r.decimals, r.cached = value, true
		r.mu.Unlock()
	}

	return value, err
}

// AddDecimals queues a Decimals read in the batch.
func (r *ERC20Reader) AddDecimals(batch *evmkit.Multi) evmkit.MultiValue[uint8] {
	return contract.AddCall[uint8](batch, r.c, "decimals")
}

// Parse converts a decimal amount using this token's precision.
func (r *ERC20Reader) Parse(ctx context.Context, amount string) (*big.Int, error) {
	d, err := r.Decimals(ctx)
	if err != nil {
		return nil, err
	}

	return units.Parse(amount, d)
}

// ParseAmount converts decimal text into a token-bound amount.
func (r *ERC20Reader) ParseAmount(ctx context.Context, text string) (units.Amount, error) {
	decimals, err := r.Decimals(ctx)
	if err != nil {
		return units.Amount{}, err
	}

	symbol, err := r.Symbol(ctx)
	if err != nil {
		return units.Amount{}, err
	}

	return units.ParseAmount(text, units.Token{
		Address:  r.Address(),
		ChainID:  r.chainID,
		Decimals: decimals,
		Symbol:   symbol,
	})
}

// Format converts raw token units to a decimal string.
func (r *ERC20Reader) Format(ctx context.Context, amount *big.Int) (string, error) {
	d, err := r.Decimals(ctx)
	if err != nil {
		return "", err
	}

	return units.FormatUnits(amount, d), nil
}

// PermitNonce reads an owner's EIP-2612 permit nonce.
func (r *ERC20Reader) PermitNonce(ctx context.Context, a common.Address) (*big.Int, error) {
	return contract.Call[*big.Int](ctx, r.c, "nonces", a)
}

// AddPermitNonce queues a PermitNonce read in the batch.
func (r *ERC20Reader) AddPermitNonce(batch *evmkit.Multi, a common.Address) evmkit.MultiValue[*big.Int] {
	return contract.AddCall[*big.Int](batch, r.c, "nonces", a)
}

// DomainSeparator reads the token's EIP-712 domain separator.
func (r *ERC20Reader) DomainSeparator(ctx context.Context) ([32]byte, error) {
	return contract.Call[[32]byte](ctx, r.c, "DOMAIN_SEPARATOR")
}

// AddDomainSeparator queues a DomainSeparator read in the batch.
func (r *ERC20Reader) AddDomainSeparator(batch *evmkit.Multi) evmkit.MultiValue[[32]byte] {
	return contract.AddCall[[32]byte](batch, r.c, "DOMAIN_SEPARATOR")
}

// ERC20Writer signs token writes through a wallet.
type ERC20Writer struct {
	*ERC20Reader
	wallet *evmkit.Wallet
}

// WithWallet enables ERC-20 writes.
func (r *ERC20Reader) WithWallet(w *evmkit.Wallet) *ERC20Writer {
	return &ERC20Writer{
		r,
		w,
	}
}

// Transfer sends amount units to the recipient.
func (w *ERC20Writer) Transfer(ctx context.Context, to common.Address, amount *big.Int, opts ...evmkit.TxOption) (*evmkit.Pending, error) {
	return w.amountWrite(ctx, amount, "transfer", []any{to, amount}, opts)
}

// TransferAmount sends a token-bound amount. The asset and precision must
// match this reader, and a supplied chain ID must match the reader and wallet.
func (w *ERC20Writer) TransferAmount(ctx context.Context, to common.Address, amount units.Amount, opts ...evmkit.TxOption) (*evmkit.Pending, error) {
	if amount.Token != w.Address() || w.chainID != w.wallet.Client().ChainID() || amount.ChainID != 0 && amount.ChainID != w.chainID {
		return nil, units.ErrIncompatibleAmount
	}

	decimals, err := w.Decimals(ctx)
	if err != nil {
		return nil, err
	}

	if amount.Decimals != decimals {
		return nil, units.ErrIncompatibleAmount
	}

	value := amount.Value
	if value == nil {
		value = new(big.Int)
	}

	return w.Transfer(ctx, to, value, opts...)
}

// TransferFrom sends units using the signer's allowance.
func (w *ERC20Writer) TransferFrom(ctx context.Context, from, to common.Address, amount *big.Int, opts ...evmkit.TxOption) (*evmkit.Pending, error) {
	return w.amountWrite(ctx, amount, "transferFrom", []any{from, to, amount}, opts)
}

// Approve sets the spender's allowance.
func (w *ERC20Writer) Approve(ctx context.Context, spender common.Address, amount *big.Int, opts ...evmkit.TxOption) (*evmkit.Pending, error) {
	return w.amountWrite(ctx, amount, "approve", []any{spender, amount}, opts)
}

// Unlimited returns a fresh maximum uint256 allowance.
func Unlimited() *big.Int {
	return new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1))
}

func checkAmount(n *big.Int) error {
	if n == nil || n.Sign() < 0 || n.BitLen() > 256 {
		return errors.New("tokens: expected a uint256 amount")
	}

	return nil
}

func (w *ERC20Writer) amountWrite(ctx context.Context, amount *big.Int, method string, args []any, opts []evmkit.TxOption) (*evmkit.Pending, error) {
	if err := checkAmount(amount); err != nil {
		return nil, err
	}

	options := append([]evmkit.TxOption{evmkit.ValidateSimulation(checkERC20Result)}, opts...)

	return contract.Write(ctx, w.c, w.wallet, method, args, options...)
}

// ErrERC20Result reports a false or malformed result from an ERC-20 write simulation.
var ErrERC20Result = errors.New("ERC-20 write simulation returned false or malformed data")

func checkERC20Result(output []byte) error {
	// Legacy implementations may omit the return value.
	success := [32]byte{31: 1}
	if len(output) != 0 && !bytes.Equal(output, success[:]) {
		return ErrERC20Result
	}

	return nil
}

// EnsureAllowance skips approval if the current allowance is already sufficient.
// For tokens that require a zero allowance before a nonzero approval, submit
// and settle a separate Approve with zero before calling EnsureAllowance.
func (w *ERC20Writer) EnsureAllowance(ctx context.Context, spender common.Address, amount *big.Int, opts ...evmkit.TxOption) (*evmkit.Pending, error) {
	if err := checkAmount(amount); err != nil {
		return nil, err
	}

	current, err := w.Allowance(ctx, w.wallet.Address(), spender)
	if err != nil {
		return nil, err
	}

	if current.Cmp(amount) >= 0 {
		return evmkit.Completed(), nil
	}

	return w.Approve(ctx, spender, amount, opts...)
}

// Permit submits an EIP-2612 approval signed by the owner.
func (w *ERC20Writer) Permit(ctx context.Context, owner, spender common.Address, amount, deadline *big.Int, v uint8, r, s [32]byte, opts ...evmkit.TxOption) (*evmkit.Pending, error) {
	if err := checkAmount(deadline); err != nil {
		return nil, err
	}

	return w.amountWrite(ctx, amount, "permit", []any{owner, spender, amount, deadline, v, r, s}, opts)
}

// TransferFilter filters ERC-20 transfers by indexed participants.
type TransferFilter struct {
	From []common.Address
	To   []common.Address
}

// TransferEvent contains a decoded ERC-20 transfer.
type TransferEvent struct {
	From  common.Address
	To    common.Address
	Value *big.Int
	Raw   evmkit.Log
}

// Cursor returns the transfer's checkpoint.
func (e TransferEvent) Cursor() evmkit.Cursor {
	return e.Raw.Cursor()
}

// Removed reports a noncanonical transfer.
func (e TransferEvent) Removed() bool {
	return e.Raw.Removed
}

// TransferStream is a typed ERC-20 event stream.
type TransferStream struct {
	s   *contract.EventStream[TransferEvent]
	err error
}

// Transfers creates a transfer stream with optional address topics.
func (r *ERC20Reader) Transfers(ctx context.Context, filter TransferFilter) *TransferStream {
	s, err := contract.Events[TransferEvent](ctx, r.c, "Transfer", topicAddresses(filter.From), topicAddresses(filter.To))

	return &TransferStream{
		s,
		err,
	}
}

func topicAddresses(addrs []common.Address) []common.Hash {
	out := make([]common.Hash, len(addrs))
	for i, a := range addrs {
		out[i] = common.BytesToHash(a[:])
	}

	return out
}

// From sets the inclusive start of a stream.
func (s *TransferStream) From(n uint64) *TransferStream {
	if s.err != nil {
		return s
	}

	return &TransferStream{
		s.s.From(n),
		nil,
	}
}

// Resume starts from a saved cursor.
func (s *TransferStream) Resume(c evmkit.Cursor) *TransferStream {
	if s.err != nil {
		return s
	}

	return &TransferStream{
		s.s.Resume(c),
		nil,
	}
}

// Unconfirmed requests removal events for logs observed at the head.
func (s *TransferStream) Unconfirmed() *TransferStream {
	if s.err != nil {
		return s
	}

	return &TransferStream{
		s.s.Unconfirmed(),
		nil,
	}
}

// Watch follows live transfers.
func (s *TransferStream) Watch() iter.Seq2[TransferEvent, error] {
	if s.err != nil {
		return s.failure()
	}

	return transferEvents(s.s.Watch())
}

// Between reads past transfers across an inclusive block range.
func (s *TransferStream) Between(from uint64, to evmkit.BlockRef) iter.Seq2[TransferEvent, error] {
	if s.err != nil {
		return s.failure()
	}

	return transferEvents(s.s.Between(from, to))
}

func (s *TransferStream) failure() iter.Seq2[TransferEvent, error] {
	return func(yield func(TransferEvent, error) bool) {
		yield(TransferEvent{}, s.err)
	}
}

func transferEvents(source iter.Seq2[contract.Event[TransferEvent], error]) iter.Seq2[TransferEvent, error] {
	return func(yield func(TransferEvent, error) bool) {
		for event, err := range source {
			v := event.Value

			v.Raw = event.Raw
			if !yield(v, err) {
				return
			}
		}
	}
}
