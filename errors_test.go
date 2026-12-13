package evmkit

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestErrorClassification(t *testing.T) {
	unknown := errors.Join(ErrBroadcastUnknown, ErrUnavailable, context.DeadlineExceeded)
	for _, tc := range []struct {
		err   error
		retry bool
	}{
		{
			nil,
			false,
		}, {
			ErrUnavailable,
			true,
		}, {
			ErrRateLimited,
			true,
		}, {
			ErrReverted,
			false,
		}, {
			ErrJournal,
			false,
		}, {
			unknown,
			false,
		},
	} {
		if IsRetryable(tc.err) != tc.retry {
			t.Errorf("IsRetryable(%v) = %t", tc.err, !tc.retry)
		}
	}

	typed := errors.New("contract blocked transfer")

	revert := &RevertError{
		Reason: "blocked",
		Custom: typed,
	}
	if !errors.Is(revert, ErrReverted) || !errors.Is(revert, typed) || !strings.Contains(revert.Error(), "blocked") {
		t.Fatalf("revert = %v", revert)
	}

	rpcErr := &RPCError{
		Code:     -32000,
		Message:  "raw-provider-token",
		Endpoint: "https://example.test/***",
		Method:   "eth_call",
		cause:    ErrNonceTooLow,
	}
	if !errors.Is(rpcErr, ErrNonceTooLow) || strings.Contains(rpcErr.Error(), rpcErr.Message) {
		t.Fatalf("RPC error = %v", rpcErr)
	}

	if got := (&DecodeError{
		Field:    "value",
		Expected: "uint64",
		Actual:   "string",
	}).Error(); !strings.Contains(got, "value: expected uint64, got string") {
		t.Fatalf("decode error = %q", got)
	}
}
