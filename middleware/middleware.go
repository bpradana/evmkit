// Package middleware provides composable evmkit RPC middleware.
package middleware

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/bpradana/evmkit"
)

// Header adds a header to downstream requests. Use endpoint middleware for provider credentials.
func Header(name, value string) evmkit.Middleware {
	return func(next evmkit.Handler) evmkit.Handler {
		return func(ctx context.Context, req *evmkit.Request) (*evmkit.Response, error) {
			copied := *req

			copied.Header = req.Header.Clone()
			if copied.Header == nil {
				copied.Header = make(http.Header)
			}

			copied.Header.Set(name, value)

			return next(ctx, &copied)
		}
	}
}

// RateLimit spaces calls at the requested rate. Install separately for each endpoint.
func RateLimit(perSecond float64) evmkit.Middleware {
	return func(next evmkit.Handler) evmkit.Handler {
		var (
			mu    sync.Mutex
			ready time.Time
		)

		return func(ctx context.Context, req *evmkit.Request) (*evmkit.Response, error) {
			if !(perSecond > 0) {
				return nil, errors.New("middleware: rate limit must be positive")
			}

			mu.Lock()
			delay := time.Until(ready)
			ready = time.Now().Add(max(delay, 0) + time.Duration(min(float64(time.Second)/perSecond, float64(24*time.Hour))))
			mu.Unlock()

			if delay > 0 {
				timer := time.NewTimer(delay)
				defer timer.Stop()

				select {
				case <-timer.C:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}

			return next(ctx, req)
		}
	}
}

// Log records method names and latency without logging RPC parameters or provider URLs.
func Log(log *slog.Logger) evmkit.Middleware {
	return func(next evmkit.Handler) evmkit.Handler {
		return func(ctx context.Context, req *evmkit.Request) (*evmkit.Response, error) {
			start := time.Now()

			resp, err := next(ctx, req)
			if log != nil {
				log.DebugContext(ctx, "evmkit RPC", "method", req.Method, "batch", req.IsBatch(), "duration", time.Since(start), "failed", err != nil || resp != nil && resp.Err != nil)
			}

			return resp, err
		}
	}
}

// CacheImmutable caches block-by-hash lookups. Use a separate cache per chain.
func CacheImmutable(cache evmkit.Cache) evmkit.Middleware {
	return func(next evmkit.Handler) evmkit.Handler {
		return func(ctx context.Context, req *evmkit.Request) (*evmkit.Response, error) {
			if cache == nil || req.Method != "eth_getBlockByHash" {
				return next(ctx, req)
			}

			key, err := json.Marshal(req.Params)
			if err != nil {
				return next(ctx, req)
			}

			if result, ok := cache.Get(string(key)); ok {
				return &evmkit.Response{
					Result: result,
				}, nil
			}

			resp, err := next(ctx, req)
			if err == nil && resp != nil && resp.Err == nil && string(resp.Result) != "null" && len(resp.Result) > 0 {
				cache.Set(string(key), resp.Result)
			}

			return resp, err
		}
	}
}
