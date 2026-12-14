package userop

import (
	"context"
	"errors"
	"math/big"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/chains"
	"github.com/ethereum/go-ethereum/accounts"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
)

// Version identifies the EntryPoint hashing and submission rules.
type Version string

const (
	V07 Version = "0.7"
	V08 Version = "0.8"
)

// NewForChain uses the canonical EntryPoint configured on the supplied chain.
func NewForChain(rpc evmkit.RPC, chain chains.Chain, version Version) (*Bundler, error) {
	var address string

	switch version {
	case V07:
		address = chain.EntryPointV07
	case V08:
		address = chain.EntryPointV08
	default:
		return nil, errors.New("userop: unsupported EntryPoint version")
	}

	return New(rpc, common.HexToAddress(address))
}

// HashConfig selects an EntryPoint domain. Delegate is used for a v0.8
// operation with the 0x7702 factory marker. It must match the active delegation
// when the operation does not carry a new authorization.
type HashConfig struct {
	Version    Version
	ChainID    uint64
	EntryPoint common.Address
	Delegate   common.Address
}

var (
	packedType     = crypto.Keccak256([]byte("PackedUserOperation(address sender,uint256 nonce,bytes initCode,bytes callData,bytes32 accountGasLimits,uint256 preVerificationGas,bytes32 gasFees,bytes paymasterAndData)"))
	domainType     = crypto.Keccak256([]byte("EIP712Domain(string name,string version,uint256 chainId,address verifyingContract)"))
	domainName     = crypto.Keccak256([]byte("ERC4337"))
	domainVersion  = crypto.Keccak256([]byte("1"))
	setCodeFactory = common.Address{
		0x77, 0x02,
	}
)

// Hash computes the operation hash for EntryPoint v0.7 or v0.8. Signature
// bytes are excluded. The operation must contain its final gas and fee values.
func Hash(op Operation, config HashConfig) (common.Hash, error) {
	if config.ChainID == 0 || config.EntryPoint == (common.Address{}) || op.Sender == (common.Address{}) {
		return common.Hash{}, errors.New("userop: sender, chain ID, and EntryPoint are required")
	}

	if config.Version != V07 && config.Version != V08 {
		return common.Hash{}, errors.New("userop: unsupported EntryPoint version")
	}

	nonce, err := operationWord(op.Nonce, 32)
	if err != nil {
		return common.Hash{}, err
	}

	tip, err := operationWord(op.MaxPriorityFeePerGas, 16)
	if err != nil {
		return common.Hash{}, err
	}

	fee, err := operationWord(op.MaxFeePerGas, 16)
	if err != nil {
		return common.Hash{}, err
	}

	if (*big.Int)(op.MaxFeePerGas).Cmp((*big.Int)(op.MaxPriorityFeePerGas)) < 0 {
		return common.Hash{}, errors.New("userop: maximum fee is below the priority fee")
	}

	initCode, err := operationInitCode(op, config)
	if err != nil {
		return common.Hash{}, err
	}

	paymaster, err := operationPaymaster(op)
	if err != nil {
		return common.Hash{}, err
	}

	var fields [][]byte
	if config.Version == V08 {
		fields = append(fields, packedType)
	}

	fields = append(fields,
		common.LeftPadBytes(op.Sender.Bytes(), 32),
		nonce,
		crypto.Keccak256(initCode),
		crypto.Keccak256(op.CallData),
		uintWord(uint64(op.VerificationGasLimit), 16),
		uintWord(uint64(op.CallGasLimit), 16),
		uintWord(uint64(op.PreVerificationGas), 32),
		tip,
		fee,
		crypto.Keccak256(paymaster),
	)

	body := crypto.Keccak256(fields...)
	chain := uintWord(config.ChainID, 32)

	point := common.LeftPadBytes(config.EntryPoint.Bytes(), 32)
	if config.Version == V07 {
		return crypto.Keccak256Hash(body, point, chain), nil
	}

	domain := crypto.Keccak256(domainType, domainName, domainVersion, chain, point)

	return crypto.Keccak256Hash([]byte{0x19, 0x01}, domain, body), nil
}

func operationInitCode(op Operation, config HashConfig) ([]byte, error) {
	if op.Factory == nil {
		if len(op.FactoryData) > 0 || op.Authorization != nil {
			return nil, errors.New("userop: factory data and authorization require a factory")
		}

		return nil, nil
	}

	if *op.Factory != setCodeFactory {
		if *op.Factory == (common.Address{}) || op.Authorization != nil {
			return nil, errors.New("userop: invalid operation factory")
		}

		return append(op.Factory.Bytes(), op.FactoryData...), nil
	}

	if config.Version != V08 {
		return nil, errors.New("userop: EIP-7702 operations require EntryPoint v0.8")
	}

	delegate := config.Delegate

	if op.Authorization != nil {
		auth := op.Authorization

		authority, err := auth.Authority()
		if err != nil || authority != op.Sender || !auth.ChainID.IsZero() && (!auth.ChainID.IsUint64() || auth.ChainID.Uint64() != config.ChainID) {
			return nil, errors.New("userop: authorization does not match the operation sender and chain")
		}

		if delegate != (common.Address{}) && delegate != auth.Address {
			return nil, errors.New("userop: delegate differs from the authorization")
		}

		delegate = auth.Address
	}

	if delegate == (common.Address{}) {
		return nil, errors.New("userop: provide the active EIP-7702 delegate")
	}

	return append(delegate.Bytes(), op.FactoryData...), nil
}

func operationPaymaster(op Operation) ([]byte, error) {
	if op.Paymaster == nil {
		if op.PaymasterVerificationGasLimit != nil || op.PaymasterPostOpGasLimit != nil || len(op.PaymasterData) != 0 {
			return nil, errors.New("userop: paymaster fields require a paymaster address")
		}

		return nil, nil
	}

	if *op.Paymaster == (common.Address{}) || op.PaymasterVerificationGasLimit == nil || op.PaymasterPostOpGasLimit == nil {
		return nil, errors.New("userop: paymaster address and both gas limits are required")
	}

	packed := op.Paymaster.Bytes()
	packed = append(packed, uintWord(uint64(*op.PaymasterVerificationGasLimit), 16)...)
	packed = append(packed, uintWord(uint64(*op.PaymasterPostOpGasLimit), 16)...)

	return append(packed, op.PaymasterData...), nil
}

func operationWord(value *hexutil.Big, size int) ([]byte, error) {
	n := (*big.Int)(value)
	if n == nil || n.Sign() < 0 || n.BitLen() > size*8 {
		return nil, errors.New("userop: operation integer is missing or out of range")
	}

	return n.FillBytes(make([]byte, size)), nil
}

func uintWord(value uint64, size int) []byte {
	return new(big.Int).SetUint64(value).FillBytes(make([]byte, size))
}

// SignSimpleAccount signs the EIP-191 digest used by the v0.7 SimpleAccount.
// For other account implementations, use the signing scheme they validate.
func SignSimpleAccount(ctx context.Context, wallet *evmkit.Wallet, op Operation, config HashConfig) (Operation, error) {
	if wallet == nil {
		return Operation{}, evmkit.ErrNoSigner
	}

	if config.Version != V07 || config.ChainID != wallet.Client().ChainID() {
		return Operation{}, errors.New("userop: SimpleAccount signing requires a v0.7 operation on the wallet chain")
	}

	hash, err := Hash(op, config)
	if err != nil {
		return Operation{}, err
	}

	digest := common.BytesToHash(accounts.TextHash(hash.Bytes()))

	signed, err := wallet.SignDigest(ctx, digest)
	if err != nil {
		return Operation{}, err
	}

	if len(signed) != crypto.SignatureLength {
		return Operation{}, errors.New("userop: invalid account signature length")
	}

	signature := append([]byte(nil), signed...)
	if signature[64] == 27 || signature[64] == 28 {
		signature[64] -= 27
	}

	pub, err := crypto.SigToPub(digest[:], signature)
	if err != nil || crypto.PubkeyToAddress(*pub) != wallet.Address() {
		return Operation{}, errors.New("userop: signature does not match wallet")
	}

	signature[64] += 27
	op.Signature = signature

	return op, nil
}
