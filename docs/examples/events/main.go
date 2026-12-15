// Command events prints ERC-20 Transfer logs over an inclusive block range.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"strconv"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/tokens"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	if err := run(ctx, os.Stdout, os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, out io.Writer, args []string, opts ...evmkit.Option) error {
	if len(args) != 3 || os.Getenv("EVM_RPC") == "" {
		return errors.New("set EVM_RPC and pass the token contract, start block, and end block")
	}

	address, err := evmkit.ParseAddress(args[0])
	if err != nil {
		return fmt.Errorf("token address: %w", err)
	}

	start, err := strconv.ParseUint(args[1], 10, 64)
	if err != nil {
		return fmt.Errorf("start block: %w", err)
	}

	end, err := strconv.ParseUint(args[2], 10, 64)
	if err != nil || end < start {
		return errors.New("end block must be a decimal number at or after the start block")
	}

	options := append([]evmkit.Option{evmkit.WithReadOnly()}, opts...)

	client, err := evmkit.Dial(ctx, os.Getenv("EVM_RPC"), options...)
	if err != nil {
		return err
	}

	defer func() {
		_ = client.Close()
	}()

	stream := tokens.NewERC20(client, address).Transfers(ctx, tokens.TransferFilter{})
	for transfer, err := range stream.Between(start, evmkit.AtBlock(end)) {
		if err != nil {
			return err
		}

		cursor := transfer.Cursor()
		if _, err := fmt.Fprintf(out, "block=%d log=%d tx=%s from=%s to=%s raw=%s\n",
			cursor.Block, cursor.Index, transfer.Raw.TxHash, transfer.From, transfer.To, transfer.Value); err != nil {
			return err
		}
	}

	return nil
}
