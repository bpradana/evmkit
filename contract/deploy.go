package contract

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/bpradana/evmkit"
)

// Deploy ABI-encodes constructor parameters and broadcasts contract creation.
func Deploy(ctx context.Context, w *evmkit.Wallet, source, bytecode string, args []any, opts ...evmkit.TxOption) (*evmkit.Pending, error) {
	spec, err := ParseABI(strings.NewReader(source))
	if err != nil {
		return nil, err
	}

	raw, err := hex.DecodeString(strings.TrimPrefix(bytecode, "0x"))
	if err != nil {
		return nil, fmt.Errorf("contract: decode bytecode: %w", err)
	}

	if len(raw) == 0 {
		return nil, errors.New("contract: missing deployment bytecode")
	}

	arguments, err := spec.Constructor.Inputs.Pack(args...)
	if err != nil {
		return nil, err
	}

	payload := make([]any, 1, len(opts)+1)

	payload[0] = arguments
	for _, opt := range opts {
		payload = append(payload, opt)
	}

	pending := w.Deploy(ctx, raw, payload...)

	return pending, pending.Err()
}
