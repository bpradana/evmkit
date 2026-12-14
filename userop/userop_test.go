package userop_test

import (
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/bpradana/evmkit/userop"
	"github.com/ethereum/go-ethereum/common"
)

func TestBundlerLifecycle(t *testing.T) {
	point := common.HexToAddress("0x10")
	hash := common.HexToHash("0x20")

	rpc := new(evmtest.FakeRPC)
	rpc.On("eth_chainId").Return("0x539")
	rpc.On("eth_supportedEntryPoints").Return([]common.Address{point})
	rpc.On("eth_estimateUserOperationGas").Return(map[string]string{
		"callGasLimit": "0x5208",
	})
	rpc.On("eth_sendUserOperation").Return(hash)
	rpc.On("eth_getUserOperationReceipt").Return(nil)
	rpc.On("eth_getUserOperationReceipt").Return(map[string]any{
		"userOpHash": hash,
		"entryPoint": point,
		"success":    true,
	})

	client, err := evmkit.Dial(t.Context(), "https://rpc.example", evmkit.WithTransport(rpc))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = client.Close()
	})

	bundler, err := userop.New(client.RPC(), point)
	if err != nil {
		t.Fatal(err)
	}

	points, err := bundler.SupportedEntryPoints(t.Context())
	if err != nil || len(points) != 1 || points[0] != point {
		t.Fatalf("entry points = %v, %v", points, err)
	}

	op := userop.Operation{
		Sender: common.HexToAddress("0x1234"),
	}

	fees, err := bundler.EstimateGas(t.Context(), op)
	if err != nil || fees.CallGasLimit != 21000 {
		t.Fatalf("estimate = %+v, %v", fees, err)
	}

	got, err := bundler.Send(t.Context(), op)
	if err != nil || got != hash {
		t.Fatalf("send = %s, %v", got, err)
	}

	if got, err := bundler.Receipt(t.Context(), hash); err != nil || got != nil {
		t.Fatalf("receipt before inclusion = %+v, %v", got, err)
	}

	if got, err := bundler.Receipt(t.Context(), hash); err != nil || got == nil || !got.Success || got.UserOpHash != hash {
		t.Fatalf("receipt after inclusion = %+v, %v", got, err)
	}
}
