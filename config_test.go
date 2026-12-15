package evmkit

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/bpradana/evmkit/chains"
)

func TestConfigPrecedenceAndRedaction(t *testing.T) {
	t.Setenv("BASE_CHAIN_ID", "8453")
	t.Setenv("BASE_RPC", "https://user:pass@rpc.example/private?api_key=secret")
	t.Setenv("BASE_TIMEOUT", "2s")
	t.Setenv("BASE_MAX_RETRIES", "0")
	t.Setenv("BASE_CONFIRMATIONS", "3")
	t.Setenv("BASE_SIMULATE", "false")

	c, err := NewFromEnv(t.Context(), EnvPrefix("BASE_"), WithTimeout(time.Second), WithConfirmations(4), usingScript(func(context.Context, string, wireRequest) (any, error) {
		return "0x2105", nil
	}))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = c.Close()
	})

	cfg := c.Config()
	if cfg.ChainID != 8453 || cfg.Timeout != time.Second || cfg.Confirmations != 4 || cfg.MaxRetries != 0 || *cfg.Simulate {
		t.Fatalf("config = %#v", cfg)
	}

	for _, secret := range []string{"pass", "private", "secret"} {
		if strings.Contains(fmt.Sprintf("%#v", cfg), secret) || strings.Contains(cfg.String(), secret) {
			t.Errorf("config leaked %q", secret)
		}
	}

	cfg.RPC[0] = "changed"

	*cfg.Simulate = true
	if c.Config().RPC[0] == "changed" || *c.Config().Simulate {
		t.Fatal("Config mutated client")
	}
}

func TestInvalidConfigAggregatesBeforeNetwork(t *testing.T) {
	called := false
	_, err := New(t.Context(), WithChain(chains.Ethereum()), WithRPC("htp://localhost"), WithTimeout(-time.Second), WithRetry(-1, nil), WithConfirmations(0), WithMaxFee(big.NewInt(-1)), Quorum(3), usingScript(func(context.Context, string, wireRequest) (any, error) {
		called = true
		return nil, nil
	}))

	var configErr *ConfigError
	if called || !errors.As(err, &configErr) || len(configErr.Problems) != 6 {
		t.Fatalf("called = %t, config error = %v", called, err)
	}
}

func TestInvalidEnvironmentValuesAreRedacted(t *testing.T) {
	t.Setenv("EVM_GAS_MAX_BUMPS", "injected-secret")
	t.Setenv("EVM_RPC", "https://rpc.example")

	_, err := NewFromEnv(t.Context())
	if err == nil || strings.Contains(err.Error(), "injected-secret") || !strings.Contains(err.Error(), "EVM_GAS_MAX_BUMPS") {
		t.Fatalf("error = %v", err)
	}
}

func TestBackoffBounds(t *testing.T) {
	if got := ExponentialBackoff(0)(100); got != 0 {
		t.Fatalf("zero base = %s", got)
	}

	delay := ExponentialBackoff(time.Second)
	for i := 0; i < 10; i++ {
		d := delay(2)
		if d < 2*time.Second || d > 4*time.Second {
			t.Errorf("attempt 2 = %s", d)
		}
	}

	if d := delay(99); d != 30*time.Second {
		t.Fatalf("cap = %s", d)
	}
}

func TestDialVerifiesPrimaryAndFallback(t *testing.T) {
	var primaryCalls, fallbackCalls int

	c, err := Dial(t.Context(), "http://primary.invalid", WithRPC("http://fallback.invalid"), usingScript(
		func(_ context.Context, endpoint string, req wireRequest) (any, error) {
			if req.Method != "eth_chainId" {
				t.Fatalf("unexpected RPC %s", req.Method)
			}

			if endpoint == "http://primary.invalid" {
				primaryCalls++
				return "0x1", nil
			}

			fallbackCalls++

			return "0x2", nil
		},
	))
	if c != nil || !errors.Is(err, ErrWrongChain) || primaryCalls != 1 || fallbackCalls != 1 {
		t.Fatalf("dial = %v, %v, primary calls = %d, fallback calls = %d", c, err, primaryCalls, fallbackCalls)
	}
}
