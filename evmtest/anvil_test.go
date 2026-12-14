package evmtest

import (
	"context"
	"math/big"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/units"
	"github.com/ethereum/go-ethereum/common"
)

func TestAnvilSettingsAndRPC(t *testing.T) {
	invalidBlock := uint64(0)
	if _, err := StartAnvil(t.Context(), AnvilConfig{
		ForkBlock: &invalidBlock,
	}); err == nil {
		t.Fatal("accepted a fork block without an upstream")
	}

	rpc := new(FakeRPC)
	rpc.On("eth_chainId").Return("0x7a69")
	rpc.On("anvil_impersonateAccount").Return(true)
	rpc.On("anvil_stopImpersonatingAccount").Return(true)
	rpc.On("anvil_setBalance").Return(true)
	rpc.On("anvil_setStorageAt").Return(true)

	c, err := evmkit.Dial(t.Context(), "https://rpc.example", evmkit.WithTransport(rpc))
	if err != nil {
		t.Fatal(err)
	}

	node := &Anvil{
		client: c,
	}

	t.Cleanup(func() {
		_ = node.Close()
	})

	addr := common.HexToAddress("0x123")
	if err := node.Impersonate(t.Context(), addr); err != nil {
		t.Fatal(err)
	}

	if err := node.SetBalance(t.Context(), addr, big.NewInt(8)); err != nil {
		t.Fatal(err)
	}

	if err := node.SetStorage(t.Context(), addr, common.HexToHash("0x1"), common.HexToHash("0x2")); err != nil {
		t.Fatal(err)
	}

	if err := node.StopImpersonating(t.Context(), addr); err != nil {
		t.Fatal(err)
	}

	if err := node.SetBalance(t.Context(), addr, big.NewInt(-1)); err == nil {
		t.Fatal("accepted a negative balance")
	}

	requests := rpc.Requests()
	if req := requests[len(requests)-2]; req.Method != "anvil_setStorageAt" || string(req.Params[1]) != `"0x1"` || !strings.HasSuffix(string(req.Params[2]), `02"`) {
		t.Fatalf("storage RPC = %+v", req)
	}
}

func TestStartAnvilIfInstalled(t *testing.T) {
	if _, err := exec.LookPath("anvil"); err != nil {
		t.Skip("install Foundry Anvil to run the subprocess test")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	node, err := StartAnvil(ctx, AnvilConfig{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = node.Close()
	}()

	address := common.HexToAddress("0x123")
	if err := node.SetBalance(ctx, address, big.NewInt(8)); err != nil {
		t.Fatal(err)
	}

	balance, err := node.Client().Balance(ctx, address)
	if err != nil || balance.Int64() != 8 {
		t.Fatalf("Anvil balance = %v, %v", balance, err)
	}

	if err := node.Impersonate(ctx, address); err != nil {
		t.Fatal(err)
	}

	slot, value := common.HexToHash("0x1"), common.HexToHash("0x55")
	if err := node.SetStorage(ctx, address, slot, value); err != nil {
		t.Fatal(err)
	}

	var stored common.Hash
	if err := node.Client().RPC().CallContext(ctx, &stored, "eth_getStorageAt", address, "0x1", "latest"); err != nil || stored != value {
		t.Fatalf("Anvil storage = %s, %v", stored, err)
	}

	if err := node.StopImpersonating(ctx, address); err != nil {
		t.Fatal(err)
	}
}

func TestAnvilForkIfConfigured(t *testing.T) {
	rpc := os.Getenv("EVM_TEST_FORK_RPC")
	if rpc == "" {
		t.Skip("set EVM_TEST_FORK_RPC to an Ethereum archive RPC")
	}

	fork := uint64(22_000_000)
	node := NewAnvil(t, AnvilConfig{
		ForkURL:   rpc,
		ForkBlock: &fork,
	})

	weth := common.HexToAddress("0xC02aaA39b223FE8D0A0e5C4F27eAD9083C756Cc2")

	code, err := node.Client().Code(t.Context(), weth)
	if err != nil || len(code) == 0 {
		t.Fatalf("WETH code on fork = %d bytes, %v", len(code), err)
	}
}

func TestAnvilForkRetainsLocalUpstreamState(t *testing.T) {
	if _, err := exec.LookPath("anvil"); err != nil {
		t.Skip("install Foundry Anvil to run the fork test")
	}

	source := NewAnvil(t, AnvilConfig{})

	address := common.HexToAddress("0x8a01")
	if err := source.SetBalance(t.Context(), address, big.NewInt(17)); err != nil {
		t.Fatal(err)
	}

	if err := source.Client().RPC().CallContext(t.Context(), nil, "evm_mine"); err != nil {
		t.Fatal(err)
	}

	fork, err := source.Client().BlockNumber(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	node := NewAnvil(t, AnvilConfig{
		ForkURL:   source.Client().Config().RPC[0],
		ForkBlock: &fork,
	})

	balance, err := node.Client().Balance(t.Context(), address)
	if err != nil || balance.Int64() != 17 {
		t.Fatalf("fork balance = %v, %v", balance, err)
	}

	if err := node.SetBalance(t.Context(), address, big.NewInt(23)); err != nil {
		t.Fatal(err)
	}

	balance, err = source.Client().Balance(t.Context(), address)
	if err != nil || balance.Int64() != 17 {
		t.Fatalf("upstream balance after fork mutation = %v, %v", balance, err)
	}
}

func ExampleNewAnvil() {
	testOnFork := func(t *testing.T) {
		height := uint64(22_000_000)
		fork := NewAnvil(t, AnvilConfig{
			ForkURL:   os.Getenv("EVM_TEST_FORK_RPC"),
			ForkBlock: &height,
		})

		alice := fork.Account("alice")
		AssertBalance(t, fork, alice.Address(), units.Ether("10000"))
	}

	_ = testOnFork
}
