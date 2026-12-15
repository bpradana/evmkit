package tokens

import (
	"context"
	"fmt"
	"math/big"
	"strings"
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

func TestSignPermitRecoversOwner(t *testing.T) {
	chain := evmtest.New(t)
	owner := chain.Account("alice")
	spender := chain.Account("bob").Address()
	token := common.HexToAddress("0x101")
	domain := common.HexToHash("0x1234")
	rpc := new(evmtest.FakeRPC)
	rpc.On("eth_chainId").Return("0x539")
	rpc.On("eth_call").Return(common.BigToHash(big.NewInt(3)).Hex())
	rpc.On("eth_call").Return(domain.Hex())

	c, err := evmkit.Dial(t.Context(), "https://rpc.example", evmkit.WithTransport(rpc))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = c.Close()
	})

	writer := NewERC20(c, token).WithWallet(c.WithSigner(owner))
	amount, deadline := big.NewInt(17), big.NewInt(1_700_000_000)

	sig, err := writer.SignPermit(t.Context(), spender, amount, deadline)
	if err != nil {
		t.Fatal(err)
	}

	messageType := crypto.Keccak256Hash([]byte("Permit(address owner,address spender,uint256 value,uint256 nonce,uint256 deadline)"))
	body := crypto.Keccak256(messageType[:], addressWord(owner.Address()).Bytes(), addressWord(spender).Bytes(), uintWord(amount).Bytes(), uintWord(big.NewInt(3)).Bytes(), uintWord(deadline).Bytes())

	encoded := append(sig.R[:], sig.S[:]...)
	encoded = append(encoded, sig.V)
	assertPermitSigner(t, owner.Address(), domain, body, encoded)
}

func assertPermitSigner(t *testing.T, want common.Address, domain common.Hash, body, signature []byte) {
	t.Helper()

	digest := crypto.Keccak256Hash([]byte{0x19, 0x01}, domain[:], body)

	sig := append([]byte(nil), signature...)
	if len(sig) != 65 || sig[64] < 27 {
		t.Fatalf("not a Solidity signature: %x", sig)
	}

	sig[64] -= 27

	pub, err := crypto.SigToPub(digest[:], sig)
	if err != nil || crypto.PubkeyToAddress(*pub) != want {
		t.Fatalf("recovery = %v, %v; want %s", pub, err, want)
	}
}

func ExampleERC20Writer_SignPermit() {
	ctx := context.Background()
	rpc := new(evmtest.FakeRPC)
	rpc.On("eth_chainId").Return("0x539")
	rpc.On("eth_call").Return(common.Hash{}.Hex())
	rpc.On("eth_call").Return(common.HexToHash("0x1234").Hex())

	client, err := evmkit.Dial(ctx, "https://rpc.example", evmkit.WithTransport(rpc))
	if err != nil {
		panic(err)
	}
	defer func() {
		_ = client.Close()
	}()

	// Public test key. Use your configured signer for an actual approval.
	owner, err := evmkit.PrivateKey(strings.Repeat("01", 32))
	if err != nil {
		panic(err)
	}

	writer := NewERC20(client, common.HexToAddress("0x1234")).WithWallet(client.WithSigner(owner))
	deadline := big.NewInt(4_000_000_000)
	spender := common.HexToAddress("0x5678")

	signature, err := writer.SignPermit(ctx, spender, big.NewInt(1_000_000), deadline)
	if err != nil {
		panic(err)
	}

	fmt.Println(signature.V == 27 || signature.V == 28)
	// Output: true
}
