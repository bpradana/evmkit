package contract_test

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/contract"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/bpradana/evmkit/tokens"
	"github.com/bpradana/evmkit/units"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
)

func TestDecodeScalarsAndNamedFields(t *testing.T) {
	fake := new(evmtest.FakeRPC)
	fake.On("eth_chainId").Return("0x1")
	fake.On("eth_call").Return("0x0000000000000000000000000000000000000000000000000000000000000009")
	fake.On("eth_call").Return("0x00000000000000000000000000000000000000000000000000000000000000110000000000000000000000000000000000000000000000000000000000000009")

	c, err := evmkit.Dial(t.Context(), "https://rpc.example", evmkit.WithTransport(fake))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = c.Close()
	})

	addr := common.HexToAddress("0x1")
	token := tokens.ERC20(c, addr)

	n, err := token.BalanceOf(t.Context(), addr)
	if err != nil || n.Cmp(big.NewInt(9)) != 0 {
		t.Fatalf("balance = %v, %v", n, err)
	}

	reader := contract.MustFromABI(c, addr, `["function reserves() view returns (uint256 reserve0, uint256 reserve1)"]`)

	type reserves struct {
		Reserve1 *big.Int
		Reserve0 *big.Int
	}

	r, err := contract.Call[reserves](t.Context(), reader, "reserves")
	if err != nil || r.Reserve0.Cmp(big.NewInt(17)) != 0 || r.Reserve1.Cmp(big.NewInt(9)) != 0 {
		t.Fatalf("reserves = %+v, %v", r, err)
	}
}

type denied struct {
	Owner common.Address
}

func (*denied) Error() string {
	return "access denied"
}

func TestRegisterErrorDecodesTypedRevert(t *testing.T) {
	const source = `[
		{"type":"function","name":"read","stateMutability":"view","inputs":[],"outputs":[{"type":"uint256"}]},
		{"type":"error","name":"Denied","inputs":[{"name":"owner","type":"address"}]}
	]`

	owner := common.HexToAddress("0xA")

	parsed, err := contract.ParseABI(strings.NewReader(source))
	if err != nil {
		t.Fatal(err)
	}

	custom := parsed.Errors["Denied"]

	args, err := custom.Inputs.Pack(owner)
	if err != nil {
		t.Fatal(err)
	}

	raw := append(custom.ID[:4:4], args...)
	fake := new(evmtest.FakeRPC)
	fake.On("eth_chainId").Return("0x1")
	fake.On("eth_call").Fail(evmtest.RPCFailure{
		Code:    3,
		Message: "reverted",
		Data:    hexutil.Encode(raw),
	})

	client, err := evmkit.Dial(t.Context(), "http://mock.invalid", evmkit.WithTransport(fake))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = client.Close()
	})

	c := contract.MustFromABI(client, owner, source)
	_, err = contract.Call[*big.Int](t.Context(), c, "read")

	var generic *contract.CustomError
	if !errors.As(err, &generic) || generic.Name != "Denied" || generic.Args[0] != owner {
		t.Fatalf("generic revert = %v", err)
	}

	contract.RegisterError[denied](c, "missing")
	contract.RegisterError[denied](c, "Denied")
	_, err = contract.Call[*big.Int](t.Context(), c, "read")

	var typed *denied
	if !errors.As(err, &typed) || typed.Owner != owner {
		t.Fatalf("typed revert = %#v, error = %v", typed, err)
	}
}

func TestContractValidationAndWriteValue(t *testing.T) {
	chain := evmtest.New(t)
	alice, bob := chain.Account("alice"), chain.Account("bob")

	const source = `{"abi":[
		{"type":"function","name":"accept","stateMutability":"payable","inputs":[{"type":"bool"}],"outputs":[]},
		{"type":"function","name":"flag","stateMutability":"view","inputs":[],"outputs":[{"type":"bool"}]},
		{"type":"function","name":"pair","stateMutability":"view","inputs":[],"outputs":[{"name":"a","type":"bool"},{"name":"b","type":"bool"}]}
	]}`

	client := chain.Client()

	if _, err := contract.FromABI(nil, bob.Address(), source); err == nil {
		t.Fatal("nil client accepted")
	}

	if _, err := contract.FromABI(client, bob.Address(), "{"); err == nil {
		t.Fatal("invalid ABI accepted")
	}

	c := contract.MustFromABI(client, bob.Address(), source)
	if _, err := c.Pack("missing"); err == nil {
		t.Fatal("unknown method encoded")
	}

	if _, err := c.Pack("accept", "invalid"); err == nil {
		t.Fatal("invalid argument encoded")
	}

	if _, err := contract.Decode[bool](c, "missing", nil); err == nil {
		t.Fatal("unknown method decoded")
	}

	if _, err := contract.Decode[bool](c, "flag", []byte{1}); err == nil {
		t.Fatal("truncated output decoded")
	}

	encoded := make([]byte, 64)
	encoded[31], encoded[63] = 1, 1

	var decode *evmkit.DecodeError
	if _, err := contract.Decode[string](c, "flag", encoded[:32]); !errors.As(err, &decode) {
		t.Fatalf("scalar DecodeError = %v", err)
	}

	if _, err := contract.Decode[struct {
		A bool
	}](c, "pair", encoded); !errors.As(err, &decode) {
		t.Fatalf("short struct DecodeError = %v", err)
	}

	w := client.WithSigner(alice)
	if err := contract.Write(t.Context(), c, w, "missing", nil).Err(); err == nil {
		t.Fatal("unknown method sent")
	}

	p := contract.WriteValue(t.Context(), c, w, units.Ether("1"), "accept", []any{true}, evmkit.Key("write-value"))
	if err := p.Err(); err != nil {
		t.Fatal(err)
	}

	chain.Mine(1)

	if _, err := p.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}

	evmtest.AssertBalance(t, chain, bob.Address(), units.Ether("10001"))
}

func ExampleCall() {
	ctx := context.Background()
	rpc := new(evmtest.FakeRPC)
	rpc.On("eth_chainId").Return("0x1")
	rpc.On("eth_call").Return("0x0000000000000000000000000000000000000000000000000000000000000009")

	client, err := evmkit.Dial(ctx, "https://rpc.example", evmkit.WithTransport(rpc))
	if err != nil {
		panic(err)
	}
	defer func() {
		_ = client.Close()
	}()

	counter := contract.MustFromABI(client, common.HexToAddress("0x1234"),
		`["function count() view returns (uint256)"]`,
	)

	count, err := contract.Call[*big.Int](ctx, counter, "count")
	if err != nil {
		panic(err)
	}

	fmt.Println(count)
	// Output: 9
}

func ExampleMethodCall_Send() {
	ctx := context.Background()

	chain, err := evmtest.Open(ctx)
	if err != nil {
		panic(err)
	}
	defer func() {
		_ = chain.Close()
	}()

	wallet := chain.Client().WithSigner(chain.Account("alice"))

	// This fixture accepts any calldata and does not write storage.
	deploy := wallet.DeployCode(ctx, []byte{0x60, 0x01, 0x60, 0x00, 0xf3})
	if err := deploy.Err(); err != nil {
		panic(err)
	}

	chain.Mine(1)

	deployed, err := deploy.Wait(ctx)
	if err != nil {
		panic(err)
	}

	switchContract := contract.MustFromABI(chain.Client(), deployed.ContractAddress,
		`["function setEnabled(bool enabled)"]`,
	)

	write := switchContract.Method("setEnabled", true).Send(ctx, wallet, evmkit.Key("enable-feature"))
	if err := write.Err(); err != nil {
		panic(err)
	}

	chain.Mine(1)

	receipt, err := write.Wait(ctx)
	if err != nil {
		panic(err)
	}

	fmt.Println(receipt.Status)
	// Output: 1
}

func ExampleAddCall() {
	ctx := context.Background()
	rpc := new(evmtest.FakeRPC)
	rpc.On("eth_chainId").Return("0x539")
	rpc.On("eth_call").Return(common.BigToHash(big.NewInt(9)).Hex())

	client, err := evmkit.Dial(ctx, "https://rpc.example", evmkit.WithTransport(rpc))
	if err != nil {
		panic(err)
	}
	defer func() {
		_ = client.Close()
	}()

	counter := contract.MustFromABI(client, common.HexToAddress("0x1234"),
		`["function count() view returns (uint256)"]`,
	)
	batch := client.Multi(ctx)
	count := contract.AddCall[*big.Int](batch, counter, "count")

	results, err := batch.Do()
	if err != nil {
		panic(err)
	}

	value, err := count.Get(results)
	if err != nil {
		panic(err)
	}

	fmt.Println(value)
	// Output: 9
}
