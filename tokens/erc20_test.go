package tokens

import (
	"errors"
	"math/big"
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/chains"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/bpradana/evmkit/units"
	"github.com/ethereum/go-ethereum/common"
)

func TestERC20AmountsAndAllowanceSkip(t *testing.T) {
	fake := new(evmtest.FakeRPC)
	fake.On("eth_chainId").Return("0x1")
	fake.On("eth_call").Return("0x0000000000000000000000000000000000000000000000000000000000000006")
	fake.On("eth_call").Return("0x0000000000000000000000000000000000000000000000000000000000000064")

	c, err := evmkit.Dial(t.Context(), "http://mock.invalid", evmkit.WithTransport(fake))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = c.Close()
	})

	token := NewERC20(c, common.HexToAddress("0x1"))

	amount, err := token.Parse(t.Context(), "25.50")
	if err != nil || amount.Int64() != 25500000 {
		t.Fatalf("parsed = %v, %v", amount, err)
	}

	if got, err := token.Format(t.Context(), amount); got != "25.5" || err != nil {
		t.Fatalf("formatted = %q, %v", got, err)
	}

	w := token.WithWallet(c.WithSigner(nil))

	p, err := w.EnsureAllowance(t.Context(), common.HexToAddress("0x2"), big.NewInt(100))
	if err != nil {
		t.Fatal(err)
	}

	if r, err := p.Wait(t.Context()); err != nil || r == nil || r.Receipt == nil || !r.NoOp || r.BlockNumber != nil {
		t.Fatalf("allowance no-op = %v, %v", r, err)
	}

	for _, request := range fake.Requests() {
		if request.Method == "eth_sendRawTransaction" {
			t.Fatal("sufficient allowance triggered a send")
		}
	}

	if _, err := w.Transfer(t.Context(), common.Address{}, big.NewInt(-1)); err == nil {
		t.Fatal("negative amount accepted")
	}

	maximum := Unlimited()
	maximum.SetInt64(1)

	if Unlimited().BitLen() != 256 {
		t.Fatal("Unlimited returned shared mutable state")
	}
}

func TestAddBalanceOfReturnsTypedResult(t *testing.T) {
	rpc := new(evmtest.FakeRPC)
	rpc.On("eth_chainId").Return("0x539")
	rpc.On("eth_call").Return(common.BigToHash(big.NewInt(42)).Hex())

	client, err := evmkit.Dial(t.Context(), "https://rpc.example",
		evmkit.WithTransport(rpc),
		evmkit.WithChain(chains.Custom(1337, "Local", "ETH")),
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = client.Close()
	})

	token := NewERC20(client, common.HexToAddress("0x1234"))
	batch := client.Multi(t.Context())

	value := token.AddBalanceOf(batch, common.HexToAddress("0x456"))

	if _, err := value.Get(nil); err == nil {
		t.Fatal("accepted a missing batch result")
	}

	results, err := batch.Do()
	if err != nil {
		t.Fatal(err)
	}

	balance, err := value.Get(results)
	if err != nil || balance.Int64() != 42 {
		t.Fatalf("balance = %v, %v", balance, err)
	}
}

func TestTransferAmountVerifiesAssetBeforeSigning(t *testing.T) {
	client, signer := dryRunTokenSigner(t)
	address := common.HexToAddress("0x1234")
	reader := NewERC20(client, address)
	reader.decimals, reader.cached = 6, true
	writer := reader.WithWallet(client.WithSigner(signer))
	recipient := common.HexToAddress("0x5678")

	amount, err := units.ParseAmount("1.5", units.Token{
		Address:  address,
		ChainID:  client.ChainID(),
		Decimals: 6,
		Symbol:   "USDC",
	})
	if err != nil {
		t.Fatal(err)
	}

	pending, pendingErr := writer.TransferAmount(t.Context(), recipient, amount)
	if pendingErr != nil {
		t.Fatal(pendingErr)
	}

	assertTokenTx(t, signer, pending, address, new(big.Int), "transfer(address,uint256)",
		addressWord(recipient), uintWord(big.NewInt(1_500_000)),
	)

	previous := signer.latest

	for _, invalid := range []units.Amount{
		{
			Token:    recipient,
			ChainID:  client.ChainID(),
			Decimals: 6,
			Symbol:   "USDC",
		},
		{
			Token:    address,
			ChainID:  client.ChainID() + 1,
			Decimals: 6,
		},
		{
			Token:    address,
			ChainID:  client.ChainID(),
			Decimals: 18,
		},
	} {
		if _, err := writer.TransferAmount(t.Context(), recipient, invalid); !errors.Is(err, units.ErrIncompatibleAmount) {
			t.Fatalf("mismatched asset returned %v", err)
		}
	}

	if signer.latest != previous {
		t.Fatal("an incompatible amount reached the signer")
	}
}

func TestERC20WriteSimulationResult(t *testing.T) {
	for _, tc := range []struct {
		name     string
		output   []byte
		rejected bool
	}{
		{
			name: "legacy no return",
		},
		{
			name:   "true",
			output: append(make([]byte, 31), 1),
		},
		{
			name:     "false",
			output:   make([]byte, 32),
			rejected: true,
		},
		{
			name:     "malformed",
			output:   []byte{1},
			rejected: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := checkERC20Result(tc.output); errors.Is(err, ErrERC20Result) != tc.rejected {
				t.Fatalf("result = %v, want rejected %t", err, tc.rejected)
			}
		})
	}
}
