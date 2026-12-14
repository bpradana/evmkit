package middleware

import (
	"context"
	"errors"
	"testing"

	"github.com/bpradana/evmkit"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
)

func TestOpenTelemetryWrapsRPCAndRoutingHooks(t *testing.T) {
	if _, err := OpenTelemetry(nil, nil); err == nil {
		t.Fatal("accepted missing instrumentation providers")
	}

	instrumentation, err := OpenTelemetry(tracenoop.NewTracerProvider().Tracer("test"), metricnoop.NewMeterProvider().Meter("test"))
	if err != nil {
		t.Fatal(err)
	}

	endpoint := "https://user:password@rpc.example/token"
	if host := endpointHost(endpoint); host != "rpc.example" {
		t.Fatalf("endpoint label = %q", host)
	}

	handler := instrumentation.RPC(func(_ context.Context, req *evmkit.Request) (*evmkit.Response, error) {
		if req.Method != "eth_sendRawTransaction" {
			t.Fatalf("unexpected method %s", req.Method)
		}

		return nil, evmkit.ErrUnavailable
	})

	_, err = handler(t.Context(), &evmkit.Request{
		Method:   "eth_sendRawTransaction",
		Endpoint: endpoint,
	})
	if !errors.Is(err, evmkit.ErrUnavailable) {
		t.Fatalf("handler error = %v", err)
	}

	instrumentation.Hooks.OnRetry(t.Context(), "eth_sendRawTransaction")
	instrumentation.Hooks.OnFailover(endpoint)
	instrumentation.Hooks.OnSend(evmkit.TxInfo{})
}
