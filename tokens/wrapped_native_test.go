package tokens

import (
	"bytes"
	"context"
	"encoding/json"
	"math/big"
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
)

func TestWrappedNativeDepositAndWithdraw(t *testing.T) {
	client, signer := dryRunTokenSigner(t)
	address := common.HexToAddress("0x1234")
	reader := NewWrappedNative(client, address)
	writer := reader.WithWallet(client.WithSigner(signer))
	amount := big.NewInt(123)

	if reader.Address() != address || writer.Address() != address {
		t.Fatal("wrapped token should expose the bound ERC-20 address")
	}

	pending1, err := writer.Deposit(t.Context(), amount)
	if err != nil {
		t.Fatal(err)
	}

	assertTokenTx(t, signer, pending1, address, amount, "deposit()")

	pending2, err := writer.Withdraw(t.Context(), amount)
	if err != nil {
		t.Fatal(err)
	}

	assertTokenTx(t, signer, pending2, address, new(big.Int), "withdraw(uint256)", uintWord(amount))

	pending3, err := writer.Transfer(t.Context(), signer.Address(), amount)
	if err != nil {
		t.Fatal(err)
	}

	assertTokenTx(t, signer, pending3, address, new(big.Int), "transfer(address,uint256)", addressWord(signer.Address()), uintWord(amount))

	previous := signer.latest
	overflow := new(big.Int).Lsh(big.NewInt(1), 256)

	for _, invalid := range []*big.Int{nil, big.NewInt(-1), overflow} {
		if _, err := writer.Deposit(t.Context(), invalid); err == nil {
			t.Fatalf("accepted invalid deposit amount %v", invalid)
		}

		if _, err := writer.Withdraw(t.Context(), invalid); err == nil {
			t.Fatalf("accepted invalid withdrawal amount %v", invalid)
		}
	}

	if signer.latest != previous {
		t.Fatal("invalid amounts reached the signer")
	}
}

type recordingTokenSigner struct {
	evmkit.Signer
	latest *types.Transaction
}

func (s *recordingTokenSigner) SignTx(ctx context.Context, tx *types.Transaction, id *big.Int) (*types.Transaction, error) {
	s.latest = tx

	return s.Signer.SignTx(ctx, tx, id)
}

func dryRunTokenSigner(t *testing.T) (*evmkit.Client, *recordingTokenSigner) {
	t.Helper()

	chain := evmtest.New(t, evmkit.WithDryRun())

	return chain.Client(), &recordingTokenSigner{
		Signer: chain.Account("alice"),
	}
}

func assertTokenTx(t *testing.T, signer *recordingTokenSigner, pending *evmkit.Pending, to common.Address, value *big.Int, signature string, words ...common.Hash) {
	t.Helper()

	receipt, err := pending.Wait(t.Context())
	if err != nil || receipt == nil || !receipt.DryRun {
		t.Fatalf("%s dry run failed: %v", signature, err)
	}

	tx := signer.latest
	if tx == nil || tx.To() == nil || *tx.To() != to || tx.Value().Cmp(value) != 0 {
		t.Fatalf("%s transaction has wrong destination or value: %v", signature, tx)
	}

	assertTokenCalldata(t, tx.Data(), signature, words...)
}

func uintWord(n *big.Int) common.Hash {
	return common.BytesToHash(n.Bytes())
}

func addressWord(a common.Address) common.Hash {
	return common.BytesToHash(a[:])
}

func assertTokenCalldata(t *testing.T, input []byte, signature string, words ...common.Hash) {
	t.Helper()

	expected := append([]byte(nil), crypto.Keccak256([]byte(signature))[:4]...)
	for _, word := range words {
		expected = append(expected, word[:]...)
	}

	if !bytes.Equal(input, expected) {
		t.Fatalf("%s calldata = %x, want %x", signature, input, expected)
	}
}

func tokenRPC(t *testing.T, responses ...common.Hash) (*evmkit.Client, *evmtest.FakeRPC) {
	t.Helper()

	fake := new(evmtest.FakeRPC)
	fake.On("eth_chainId").Return("0x1")

	for _, response := range responses {
		fake.On("eth_call").Return(response.Hex())
	}

	client, err := evmkit.Dial(t.Context(), "http://mock.invalid", evmkit.WithTransport(fake))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = client.Close()
	})

	return client, fake
}

func assertTokenRead(t *testing.T, fake *evmtest.FakeRPC, address common.Address, signature string, words ...common.Hash) {
	t.Helper()

	requests := fake.Requests()
	last := requests[len(requests)-1]

	if last.Method != "eth_call" {
		t.Fatalf("last request = %s, want eth_call", last.Method)
	}

	var call struct {
		Input hexutil.Bytes
		To    common.Address
	}

	if err := json.Unmarshal(last.Params[0], &call); err != nil {
		t.Fatal(err)
	}

	if call.To != address {
		t.Fatalf("call to %s, want %s", call.To, address)
	}

	assertTokenCalldata(t, call.Input, signature, words...)
}
