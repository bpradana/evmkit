// Package deployment demonstrates deploying and reading a small ABI contract.
package deployment

import (
	"context"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/contract"
)

// ABI describes the read used by the example.
const ABI = `[{"type":"function","name":"answer","stateMutability":"view","inputs":[],"outputs":[{"type":"uint256"}]}]`

// bytecode is initialization code for a runtime that returns the ABI word 42.
// The init code copies and returns the final ten bytes as deployed code.
const bytecode = "600a600c600039600a6000f3602a60005260206000f3"

// DeployAnswer broadcasts the example contract through the supplied wallet.
func DeployAnswer(ctx context.Context, wallet *evmkit.Wallet) (*evmkit.Pending, error) {
	return contract.Deploy(ctx, wallet, ABI, bytecode, nil)
}
