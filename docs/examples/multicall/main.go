// Command multicall reads ERC-20 balances for several owners.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"os"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/contract"
	"github.com/ethereum/go-ethereum/common"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := run(ctx, os.Stdout, os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, out io.Writer, args []string, opts ...evmkit.Option) error {
	if len(args) < 2 || os.Getenv("EVM_RPC") == "" {
		return errors.New("set EVM_RPC and pass a token contract followed by one or more owner addresses")
	}

	token, err := evmkit.ParseAddress(args[0])
	if err != nil {
		return fmt.Errorf("token address: %w", err)
	}

	owners := make([]common.Address, 0, len(args)-1)
	for _, input := range args[1:] {
		owner, err := evmkit.ParseAddress(input)
		if err != nil {
			return fmt.Errorf("owner address: %w", err)
		}

		owners = append(owners, owner)
	}

	options := append([]evmkit.Option{evmkit.WithReadOnly()}, opts...)

	client, err := evmkit.Dial(ctx, os.Getenv("EVM_RPC"), options...)
	if err != nil {
		return err
	}

	defer func() {
		_ = client.Close()
	}()

	tokenABI := contract.MustFromABI(client, token, `["function balanceOf(address) view returns (uint256)"]`)
	batch := client.Multi(ctx)

	for _, owner := range owners {
		calldata, err := tokenABI.Pack("balanceOf", owner)
		if err != nil {
			return err
		}

		batch.Add(token, calldata)
	}

	results, err := batch.Do()
	if err != nil {
		return err
	}

	for i, result := range results {
		if result.Err != nil {
			return fmt.Errorf("read balance for %s: %w", owners[i].Hex(), result.Err)
		}

		balance, err := contract.Decode[*big.Int](tokenABI, "balanceOf", result.Data)
		if err != nil {
			return fmt.Errorf("decode balance for %s: %w", owners[i].Hex(), err)
		}

		if _, err := fmt.Fprintf(out, "%s raw=%s\n", owners[i].Hex(), balance); err != nil {
			return err
		}
	}

	return nil
}
