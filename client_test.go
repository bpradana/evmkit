package evmkit_test

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/bpradana/evmkit/units"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

func ExampleDial() {
	ctx := context.Background()
	rpc := new(evmtest.FakeRPC)
	rpc.On("eth_chainId").Return("0x1")
	rpc.On("eth_getBalance").Return("0xde0b6b3a7640000")

	client, err := evmkit.Dial(ctx, "https://rpc.example", evmkit.WithTransport(rpc))
	if err != nil {
		panic(err)
	}
	defer func() {
		_ = client.Close()
	}()

	address := evmkit.MustAddress("0x000000000000000000000000000000000000dEaD")

	balance, err := client.Balance(ctx, address)
	if err != nil {
		panic(err)
	}

	fmt.Println(units.FormatEther(balance))
	// Output: 1
}

func TestTestnetRead(t *testing.T) {
	endpoint := os.Getenv("EVM_TEST_RPC")
	if endpoint == "" {
		t.Skip("set EVM_TEST_RPC and EVM_TEST_CHAIN_ID to run against a testnet")
	}

	id, err := strconv.ParseUint(os.Getenv("EVM_TEST_CHAIN_ID"), 10, 64)
	if err != nil || id == 0 {
		t.Fatal("set EVM_TEST_CHAIN_ID to the expected chain")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()

	c, err := evmkit.NewFromConfig(ctx, evmkit.Config{
		RPC:     []string{endpoint},
		ChainID: id,
	}, evmkit.WithReadOnly())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = c.Close()
	})

	head, err := c.BlockNumber(ctx)
	if err != nil || head == 0 {
		t.Fatalf("head = %d, error = %v", head, err)
	}

	if _, err = c.Balance(ctx, common.Address{}, evmkit.AtBlock(head)); err != nil {
		t.Fatal(err)
	}
}

func TestClientBlockSelectorsAndClose(t *testing.T) {
	chain := evmtest.New(t)
	client := chain.Client()
	chain.Mine(2)

	b, err := client.Block(t.Context(), evmkit.AtBlock(1))
	if err != nil || b.NumberU64() != 1 {
		t.Fatalf("block 1 = %v, %v", b, err)
	}

	match, err := client.Block(t.Context(), evmkit.AtHash(b.Hash()))
	if err != nil || match.Hash() != b.Hash() {
		t.Fatalf("block by hash = %v, %v", match, err)
	}

	if _, err = client.Block(t.Context(), evmkit.BlockRef("invalid")); err == nil {
		t.Fatal("invalid block tag accepted")
	}

	if _, err = client.Balance(t.Context(), common.Address{}, evmkit.Latest, evmkit.Safe); err == nil {
		t.Fatal("multiple block tags accepted")
	}

	if err = client.Close(); err != nil {
		t.Fatal(err)
	}

	if err = client.Close(); err != nil {
		t.Fatalf("second close = %v", err)
	}

	if _, err = client.BlockNumber(t.Context()); !errors.Is(err, evmkit.ErrClosed) {
		t.Fatalf("post-close head = %v", err)
	}
}

func TestClientDecodesRevertReasonAndTrace(t *testing.T) {
	const signature = "Error(string)"

	stringType, err := abi.NewType("string", "", nil)
	if err != nil {
		t.Fatal(err)
	}

	args, err := (abi.Arguments{
		{
			Type: stringType,
		},
	}).Pack("always reverts")
	if err != nil {
		t.Fatal(err)
	}

	data := append(crypto.Keccak256([]byte(signature))[:4:4], args...)
	rpc := new(evmtest.FakeRPC)
	rpc.On("eth_chainId").Return("0x1")
	rpc.On("eth_call").Fail(evmtest.RPCFailure{
		Code:    3,
		Message: "execution reverted",
		Data:    "0x" + hex.EncodeToString(data),
	})
	rpc.On("debug_traceCall").Return(map[string]string{"type": "CALL"})

	client, err := evmkit.Dial(t.Context(), "http://mock.invalid", evmkit.WithTransport(rpc), evmkit.WithRevertTrace())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = client.Close()
	})
	_, err = client.Call(t.Context(), evmkit.Call{})

	var revert *evmkit.RevertError
	if !errors.As(err, &revert) || revert.Reason != "always reverts" || !strings.Contains(string(revert.Trace), "CALL") || revert.Simulated {
		t.Fatalf("revert = %+v; cause %v", revert, err)
	}
}
