package explain

import (
	"encoding/json"
	"math/big"
	"strings"
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/contract"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

func TestExplainNativeTransfer(t *testing.T) {
	chain := evmtest.New(t)
	ctx := t.Context()
	client := chain.Client()
	to := chain.Account("bob").Address()

	pending, err := client.WithSigner(chain.Account("alice")).Send(ctx, evmkit.Tx{
		To:    to,
		Value: big.NewInt(1),
	})
	if err != nil {
		t.Fatal(err)
	}

	hash, err := pending.Hash()
	if err != nil {
		t.Fatal(err)
	}

	p, err := Explain(ctx, client, hash, Options{})
	if err != nil || p.Status != "pending" {
		t.Fatalf("pending = %+v, %v", p, err)
	}

	chain.Mine(1)

	r, err := Explain(ctx, client, hash, Options{
		Trace: true,
	})
	if err != nil || r.Status != "succeeded" || r.Gas.ExecutionFee == "" || len(r.Movements) != 1 || len(r.Limitations) == 0 {
		t.Fatalf("mined = %+v, %v", r, err)
	}

	missing, err := Explain(ctx, client, common.Hash{1}, Options{})
	if err != nil || missing.Status != "not_observed" {
		t.Fatalf("missing = %+v, %v", missing, err)
	}
}

func TestLosslessABIAndRevert(t *testing.T) {
	spec, err := contract.ParseABI(strings.NewReader(`[
{"type":"function","name":"settle","inputs":[{"name":"value","type":"uint256"}],"outputs":[]},
{"type":"function","name":"settle","inputs":[{"name":"value","type":"address"}],"outputs":[]},
{"type":"error","name":"Bad","inputs":[{"name":"value","type":"uint256"}]}]`))
	if err != nil {
		t.Fatal(err)
	}

	value := new(big.Int).Lsh(big.NewInt(1), 240)

	data, err := spec.Pack("settle", value)
	if err != nil {
		t.Fatal(err)
	}

	info := &ABI{
		Spec:   spec,
		Source: "test",
	}
	got := decodeCall(data, info)

	raw, err := json.Marshal(got)
	if err != nil || got.Signature != "settle(uint256)" || !strings.Contains(string(raw), `"`+value.String()+`"`) {
		t.Fatalf("decode = %s, %v", raw, err)
	}

	custom := spec.Errors["Bad"]

	payload, err := custom.Inputs.Pack(value)
	if err != nil {
		t.Fatal(err)
	}

	r := decodeRevert(append(custom.ID[:4:4], payload...), "test", info)
	if r.Signature != "Bad(uint256)" || r.Arguments[0].Value != value.String() {
		t.Fatalf("custom revert = %+v", r)
	}

	panicData := append([]byte{0x4e, 0x48, 0x7b, 0x71}, make([]byte, 32)...)

	panicData[len(panicData)-1] = 0x11
	if got := decodeRevert(panicData, "test", nil); got.Signature != "Panic(uint256)" || got.Arguments[0].Value != "17" {
		t.Fatalf("panic = %+v", got)
	}
}

func TestERC20LogMovement(t *testing.T) {
	e := transferABI.Events["Transfer"]
	from, to := common.Address{1}, common.Address{2}
	raw := types.Log{
		Address: common.Address{3},
		Topics:  []common.Hash{e.ID, common.BytesToHash(from[:]), common.BytesToHash(to[:])},
		Data:    common.LeftPadBytes([]byte{50}, 32),
	}

	m := tokenMovements(raw)
	if len(m) != 1 || m[0].Kind != "erc20" || m[0].From != from || m[0].To != to || m[0].Amount != "50" {
		t.Fatalf("movement %+v", m)
	}
}

func FuzzDecodeRevert(f *testing.F) {
	f.Add([]byte{0x08, 0xc3, 0x79, 0xa0})
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 8192 {
			return
		}

		if got := decodeRevert(data, "fuzz", nil); len(got.Data) != len(data) {
			t.Fatal("lost raw evidence")
		}
	})
}

func BenchmarkDecodeCall(b *testing.B) {
	spec, err := abi.JSON(strings.NewReader(`[{"type":"function","name":"transfer","inputs":[{"name":"to","type":"address"},{"name":"amount","type":"uint256"}],"outputs":[]}]`))
	if err != nil {
		b.Fatal(err)
	}

	data, err := spec.Pack("transfer", common.Address{1}, big.NewInt(42))
	if err != nil {
		b.Fatal(err)
	}

	source := &ABI{
		Spec:   spec,
		Source: "benchmark",
	}

	b.ReportAllocs()

	for b.Loop() {
		if decodeCall(data, source).Signature == "" {
			b.Fatal("call not decoded")
		}
	}
}
