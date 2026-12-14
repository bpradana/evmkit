package middleware

import (
	"context"
	"errors"
	"net/url"
	"time"

	"github.com/bpradana/evmkit"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

// Telemetry supplies RPC instrumentation and routing callbacks.
type Telemetry struct {
	RPC   evmkit.Middleware
	Hooks evmkit.Hooks
}

// OpenTelemetry creates spans and instruments RPC requests, latency, retries,
// failovers, and acknowledged sends. Install RPC as endpoint middleware to
// record individual provider attempts with their hostnames.
func OpenTelemetry(tracer trace.Tracer, meter metric.Meter) (Telemetry, error) {
	var result Telemetry

	if tracer == nil || meter == nil {
		return result, errors.New("middleware: tracer and meter are required")
	}

	requests, err := meter.Int64Counter("evmkit.rpc.requests")
	if err != nil {
		return result, err
	}

	latency, err := meter.Float64Histogram("evmkit.rpc.duration", metric.WithUnit("s"))
	if err != nil {
		return result, err
	}

	retries, err := meter.Int64Counter("evmkit.rpc.retries")
	if err != nil {
		return result, err
	}

	failovers, err := meter.Int64Counter("evmkit.rpc.failovers")
	if err != nil {
		return result, err
	}

	sends, err := meter.Int64Counter("evmkit.wallet.sends")
	if err != nil {
		return result, err
	}

	result.RPC = func(next evmkit.Handler) evmkit.Handler {
		return func(ctx context.Context, req *evmkit.Request) (*evmkit.Response, error) {
			method := req.Method
			if req.IsBatch() {
				method = "batch"
			}

			attrs := []attribute.KeyValue{attribute.String("rpc.method", method)}
			if host := endpointHost(req.Endpoint); host != "" {
				attrs = append(attrs, attribute.String("server.address", host))
			}

			spanName := "evmkit.rpc"
			if method == "eth_sendRawTransaction" {
				spanName = "evmkit.send"
			}

			ctx, span := tracer.Start(ctx, spanName, trace.WithSpanKind(trace.SpanKindClient), trace.WithAttributes(attrs...))
			defer span.End()

			start := time.Now()

			response, err := next(ctx, req)
			if err != nil || response != nil && response.Err != nil {
				span.SetStatus(codes.Error, "RPC failed")
			}

			options := metric.WithAttributes(attrs...)
			requests.Add(ctx, 1, options)
			latency.Record(ctx, time.Since(start).Seconds(), options)

			return response, err
		}
	}
	result.Hooks = evmkit.Hooks{
		OnRetry: func(ctx context.Context, method string) {
			retries.Add(ctx, 1, metric.WithAttributes(attribute.String("rpc.method", method)))
		},
		OnFailover: func(endpoint string) {
			failovers.Add(context.Background(), 1, metric.WithAttributes(attribute.String("server.address", endpointHost(endpoint))))
		},
		OnSend: func(evmkit.TxInfo) {
			sends.Add(context.Background(), 1)
		},
	}

	return result, nil
}

func endpointHost(endpoint string) string {
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return ""
	}

	return parsed.Hostname()
}
