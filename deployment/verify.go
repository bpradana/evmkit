package deployment

import (
	"context"
	"errors"
	"fmt"
	"math/big"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/contract"
	"github.com/bpradana/evmkit/explain"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
)

// Observation reports distinct checks and the block used for current-state reads.
type Observation struct {
	Address             common.Address  `json:"address"`
	Block               uint64          `json:"block"`
	BlockHash           common.Hash     `json:"blockHash"`
	Code                string          `json:"code"`
	Receipt             string          `json:"receipt"`
	Proxy               string          `json:"proxy"`
	ABI                 string          `json:"abi"`
	RuntimeCodeHash     *common.Hash    `json:"runtimeCodeHash,omitempty"`
	Implementation      *common.Address `json:"implementation,omitempty"`
	DeploymentBlock     *uint64         `json:"deploymentBlock,omitempty"`
	DeploymentBlockHash *common.Hash    `json:"deploymentBlockHash,omitempty"`
}

// Mismatch reports observed drift or invalid deployment evidence.
func (o Observation) Mismatch() bool {
	return o.Code == "missing" || o.Code == "mismatch" || o.Receipt == "mismatch" || o.Proxy == "mismatch" || o.ABI == "mismatch"
}

// Genesis reads the canonical genesis identity of the selected endpoint.
func Genesis(ctx context.Context, c *evmkit.Client) (common.Hash, error) {
	h, err := header(ctx, c, new(big.Int))
	if err != nil {
		return common.Hash{}, err
	}

	return h.Hash(), nil
}

// VerifyNetwork verifies the chain ID and, when present, genesis hash.
func (m *Manifest) VerifyNetwork(ctx context.Context, c *evmkit.Client) error {
	if c == nil {
		return errors.New("deployment: client required")
	}

	if c.ChainID() != m.ChainID {
		return evmkit.ErrWrongChain
	}

	if m.GenesisHash == nil {
		return nil
	}

	actual, err := Genesis(ctx, c)
	if err != nil {
		return err
	}

	if actual != *m.GenesisHash {
		return fmt.Errorf("%w: deployment genesis differs", evmkit.ErrWrongChain)
	}

	return nil
}

// VerifyOptions enables extra read-only evidence collection.
type VerifyOptions struct {
	Trace bool
}

// Verify observes runtime code, optional direct creation evidence, and recorded proxy state.
// The optional ABI hash identifies the local artifact, independent of on-chain compatibility.
func Verify(ctx context.Context, c *evmkit.Client, r Record, abiHash *common.Hash, opts VerifyOptions) (Observation, error) {
	o := Observation{
		Address: r.Address,
		Code:    "unknown",
		Receipt: "unknown",
		Proxy:   "unknown",
		ABI:     "unknown",
	}

	if c == nil || r.Address == (common.Address{}) {
		return o, errors.New("deployment: client and nonzero address required")
	}

	head, err := header(ctx, c, nil)
	if err != nil {
		return o, err
	}

	o.Block, o.BlockHash = head.Number.Uint64(), head.Hash()
	at := evmkit.AtBlock(o.Block)

	code, err := c.Code(ctx, r.Address, at)
	if err != nil {
		return o, err
	}

	o.Code = "missing"

	if len(code) > 0 {
		hash := crypto.Keccak256Hash(code)

		o.RuntimeCodeHash, o.Code = &hash, "present"
		if r.RuntimeCodeHash != nil {
			o.Code = compare(hash == *r.RuntimeCodeHash)
		}
	}

	if abiHash != nil && r.ABIHash != nil {
		o.ABI = compare(*abiHash == *r.ABIHash)
	}

	if r.Proxy != nil && len(code) != 0 {
		implementation, err := contract.ProxyImplementation(ctx, c, r.Address, code, at)
		if err != nil {
			return o, err
		}

		o.Implementation = &implementation
		o.Proxy = compare(implementation == r.Proxy.Implementation)
	}

	if r.DeploymentTxHash != nil {
		err := verifyReceipt(ctx, c, r, &o, opts)
		if err != nil {
			return o, err
		}
	}

	again, err := header(ctx, c, head.Number)
	if err != nil {
		return o, err
	}

	if again.Hash() != o.BlockHash {
		return o, errors.New("deployment: verification block changed")
	}

	return o, nil
}

func compare(equal bool) string {
	if equal {
		return "match"
	}

	return "mismatch"
}

func verifyReceipt(ctx context.Context, c *evmkit.Client, r Record, o *Observation, opts VerifyOptions) error {
	hash := *r.DeploymentTxHash
	o.Receipt = "unavailable"

	receipt, err := c.Receipt(ctx, hash)
	if errors.Is(err, evmkit.ErrNotFound) {
		return nil
	}

	if err != nil {
		return err
	}

	info, err := c.Transaction(ctx, hash)
	if errors.Is(err, evmkit.ErrNotFound) {
		return nil
	}

	if err != nil {
		return err
	}

	o.Receipt = "mismatch"

	if receipt == nil || receipt.TxHash != hash || receipt.BlockNumber == nil || !receipt.BlockNumber.IsUint64() ||
		receipt.Status != types.ReceiptStatusSuccessful || receipt.BlockHash == (common.Hash{}) ||
		info.Pending || info.Transaction.Hash() != hash {
		return nil
	}

	evidence := "verified"

	if info.Transaction.To() != nil {
		o.Receipt = "internal_creation_unverified"

		if !opts.Trace {
			return nil
		}

		result, err := explain.Explain(ctx, c, hash, explain.Options{
			Trace: true,
		})
		if err != nil {
			return err
		}

		if result.Trace == nil || result.Mined == nil || result.Mined.BlockHash != receipt.BlockHash {
			return nil
		}

		if !createdBy(*result.Trace, r.Address) {
			o.Receipt = "mismatch"
			return nil
		}

		evidence = "verified_trace"
	} else if receipt.ContractAddress != r.Address {
		return nil
	}

	n := receipt.BlockNumber.Uint64()

	h, err := header(ctx, c, receipt.BlockNumber)
	if err != nil {
		return err
	}

	if h.Hash() != receipt.BlockHash || r.DeploymentBlock != nil && *r.DeploymentBlock != n ||
		r.DeploymentBlockHash != nil && *r.DeploymentBlockHash != receipt.BlockHash {
		return nil
	}

	o.Receipt, o.DeploymentBlock, o.DeploymentBlockHash = evidence, &n, &receipt.BlockHash

	return nil
}

func header(ctx context.Context, c *evmkit.Client, number *big.Int) (*types.Header, error) {
	h, err := c.HeaderByNumber(ctx, number)
	if err != nil {
		return nil, err
	}

	if h == nil || h.Number == nil || !h.Number.IsUint64() || number != nil && h.Number.Cmp(number) != 0 {
		return nil, evmkit.ErrInvalidRPCResponse
	}

	return h, nil
}

// A successful CREATE under a reverted ancestor has no persistent effect.
func createdBy(frame explain.Frame, address common.Address) bool {
	if frame.Error != "" {
		return false
	}

	if (frame.Type == "CREATE" || frame.Type == "CREATE2") && frame.To != nil && *frame.To == address {
		return true
	}

	for _, child := range frame.Calls {
		if createdBy(child, address) {
			return true
		}
	}

	return false
}

// IndexerSource resolves one alias. An explicit start bypasses deployment receipt lookup,
// while implicit starts require verified canonical direct creation or opted-in trace evidence.
func (m *Manifest) IndexerSource(ctx context.Context, c *evmkit.Client, alias string, override *uint64, opts VerifyOptions) (Record, uint64, error) {
	if err := m.VerifyNetwork(ctx, c); err != nil {
		return Record{}, 0, err
	}

	r, err := m.Resolve(alias)
	if err != nil {
		return Record{}, 0, err
	}

	if override != nil {
		return r, *override, nil
	}

	if _, err := r.StartBlock(nil); err != nil {
		return Record{}, 0, err
	}

	o, err := Verify(ctx, c, r, nil, opts)
	if err != nil {
		return Record{}, 0, err
	}

	if o.Mismatch() || o.DeploymentBlock == nil || (o.Receipt != "verified" && o.Receipt != "verified_trace") {
		return Record{}, 0, ErrUnknownStart
	}

	return r, *o.DeploymentBlock, nil
}
