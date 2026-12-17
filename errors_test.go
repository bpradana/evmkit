package evmkit

import (
	"context"
	"errors"
	"math/big"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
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

func TestRecoveryHintsAndBundledRevertArguments(t *testing.T) {
	for code, guidance := range errorGuidance {
		if guidance.Hint == "" || guidance.Retry == "" || !strings.HasPrefix(guidance.DocsURL, errorReference) {
			t.Errorf("%v has incomplete guidance: %+v", code, guidance)
		}
	}

	selector := [4]byte{0xfb, 0x8f, 0x41, 0xb2}
	spender := common.HexToAddress("0x1234")

	data, err := commonReverts[selector].Inputs.Pack(spender, big.NewInt(0), big.NewInt(1_000_000_000_000_000_000))
	if err != nil {
		t.Fatal(err)
	}

	want := "ERC20InsufficientAllowance(" + spender.Hex() + ", 0, 1000000000000000000)"
	if got := commonRevertReason(selector, data); got != want {
		t.Fatalf("reason = %q, want %q", got, want)
	}
}

func TestErrorActionCategories(t *testing.T) {
	err := errors.Join(ErrCommitUnknown, ErrUnavailable)
	if !Uncertain(err) || Retryable(err) || UserFault(err) {
		t.Fatalf("incorrect category for %v", err)
	}

	if !Retryable(ErrRateLimited) || !UserFault(ErrMissingKey) {
		t.Fatal("known errors missed their categories")
	}

	if Hint(ErrMissingKey) == "" || Hint(err) == "" {
		t.Fatal("expected an actionable hint")
	}
}
