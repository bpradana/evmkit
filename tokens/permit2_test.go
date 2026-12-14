package tokens

import (
	"encoding/hex"
	"errors"
	"math/big"
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

func TestPermit2SignsAllowanceWithOnChainNonce(t *testing.T) {
	chain := evmtest.New(t)
	owner := chain.Account("alice")
	spender := chain.Account("bob").Address()
	token := common.HexToAddress("0x101")
	domain := common.HexToHash("0x1234")
	rpc := new(evmtest.FakeRPC)
	rpc.On("eth_chainId").Return("0x539")
	rpc.On("eth_call").Return("0x" + hex.EncodeToString(append(make([]byte, 64), uintWord(big.NewInt(3)).Bytes()...)))
	rpc.On("eth_call").Return(domain.Hex())

	c, err := evmkit.Dial(t.Context(), "https://rpc.example", evmkit.WithTransport(rpc))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = c.Close()
	})

	writer := Permit2(c.WithSigner(owner), common.HexToAddress("0x200"))
	amount, deadline := big.NewInt(17), big.NewInt(1_700_000_000)
	expiration := uint64(1_600_000_000)

	permit, sig, err := writer.SignPermit(t.Context(), owner.Address(), token, spender, amount, expiration, deadline)
	if err != nil || permit.Details.Nonce.Uint64() != 3 {
		t.Fatalf("permit = %+v, %v", permit, err)
	}

	detailsType := crypto.Keccak256Hash([]byte("PermitDetails(address token,uint160 amount,uint48 expiration,uint48 nonce)"))
	details := crypto.Keccak256(detailsType[:], addressWord(token).Bytes(), uintWord(amount).Bytes(), uintWord(new(big.Int).SetUint64(expiration)).Bytes(), uintWord(big.NewInt(3)).Bytes())
	permitType := crypto.Keccak256Hash([]byte("PermitSingle(PermitDetails details,address spender,uint256 sigDeadline)PermitDetails(address token,uint160 amount,uint48 expiration,uint48 nonce)"))
	body := crypto.Keccak256(permitType[:], details, addressWord(spender).Bytes(), uintWord(deadline).Bytes())
	assertPermitSigner(t, owner.Address(), domain, body, sig)

	readOnly, err := evmkit.Dial(t.Context(), "https://rpc.example", evmkit.WithTransport(rpc), evmkit.WithReadOnly())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = readOnly.Close()
	})

	relay := Permit2(readOnly.WithSigner(nil), common.HexToAddress("0x200"))
	if err = relay.Permit(t.Context(), owner.Address(), permit, sig).Err(); !errors.Is(err, evmkit.ErrReadOnly) {
		t.Fatalf("expected encoded permit to reach read-only wallet, got %v", err)
	}

	if _, _, err = writer.SignPermit(t.Context(), owner.Address(), token, spender, amount, 1<<48, deadline); err == nil {
		t.Fatal("signed a Permit2 expiration outside uint48")
	}
}
