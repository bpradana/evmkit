package middleware

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/indexer"
	"github.com/ethereum/go-ethereum/common"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

// Telemetry supplies RPC instrumentation and routing callbacks.
type Telemetry = evmkit.Telemetry

// OpenTelemetry creates spans and instruments RPC requests, latency, retries,
// failovers, and acknowledged sends. Pass the result to evmkit.WithTelemetry to
// instrument individual provider attempts.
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

	replacements, err := meter.Int64Counter("evmkit.wallet.replacements")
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
		OnReplace: func(evmkit.TxInfo) {
			replacements.Add(context.Background(), 1)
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

// OperationalMetrics records journal backlog and indexer lag at application-owned intervals.
type OperationalMetrics struct {
	stuck metric.Int64Gauge
	lag   metric.Int64Gauge
}

// NewOperationalMetrics creates instruments without starting a polling loop.
func NewOperationalMetrics(meter metric.Meter) (*OperationalMetrics, error) {
	if meter == nil {
		return nil, errors.New("middleware: meter required")
	}

	stuck, err := meter.Int64Gauge("evmkit.wallet.stuck", metric.WithUnit("{transaction}"))
	if err != nil {
		return nil, err
	}

	lag, err := meter.Int64Gauge("evmkit.indexer.lag", metric.WithUnit("{block}"))
	if err != nil {
		return nil, err
	}

	return &OperationalMetrics{
		stuck: stuck,
		lag:   lag,
	}, nil
}

// RecordJournal counts unresolved nonce slots older than the threshold.
// Grouping by nonce prevents replacements from inflating the count.
func (m *OperationalMetrics) RecordJournal(ctx context.Context, store evmkit.Store, senders []common.Address, olderThan time.Duration) error {
	if store == nil || olderThan <= 0 {
		return errors.New("middleware: store and positive stuck threshold required")
	}

	cutoff := time.Now().Add(-olderThan)

	var stuck int64

	seen := make(map[common.Address]bool, len(senders))
	for _, sender := range senders {
		if seen[sender] {
			continue
		}

		seen[sender] = true

		entries, err := store.Open(ctx, sender)
		if err != nil {
			return err
		}

		oldest := make(map[uint64]time.Time)
		for _, attempt := range entries {
			current := oldest[attempt.Nonce]
			if !attempt.CreatedAt.IsZero() && (current.IsZero() || attempt.CreatedAt.Before(current)) {
				oldest[attempt.Nonce] = attempt.CreatedAt
			}
		}

		for _, at := range oldest {
			if !at.After(cutoff) {
				stuck++
			}
		}
	}

	m.stuck.Record(ctx, stuck, metric.WithAttributes(attribute.String("chain_id", fmt.Sprint(store.ChainID()))))

	return nil
}

// RecordIndexer records lag for a configured projection and chain.
func (m *OperationalMetrics) RecordIndexer(ctx context.Context, status indexer.Status) {
	m.lag.Record(ctx, int64(min(status.Lag, math.MaxInt64)), metric.WithAttributes(
		attribute.String("chain_id", fmt.Sprint(status.ChainID)),
		attribute.String("projection", status.Name),
	))
}
