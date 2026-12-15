// Package dryrun previews a wallet transaction without broadcasting it.
package dryrun

import (
	"context"
	"errors"

	"github.com/bpradana/evmkit"
)

// Preview signs and simulates a transaction on a wallet already in dry-run mode.
func Preview(ctx context.Context, wallet *evmkit.Wallet, tx evmkit.Tx) (*evmkit.Receipt, error) {
	if wallet.Client().Config().Mode != "dry_run" {
		return nil, errors.New("preview requires evmkit.WithDryRun")
	}

	pending, err := wallet.Send(ctx, tx)
	if err != nil {
		return nil, err
	}

	return pending.Wait(ctx)
}
