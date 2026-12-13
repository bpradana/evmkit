// Command balance reads a native balance at a specific block.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/units"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := run(ctx, os.Stdout, os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, out io.Writer, args []string, opts ...evmkit.Option) error {
	if len(args) != 1 || os.Getenv("EVM_RPC") == "" {
		return errors.New("set EVM_RPC and pass an address")
	}

	address, err := evmkit.ParseAddress(args[0])
	if err != nil {
		return err
	}

	options := append([]evmkit.Option{evmkit.WithReadOnly()}, opts...)

	client, err := evmkit.Dial(ctx, os.Getenv("EVM_RPC"), options...)
	if err != nil {
		return err
	}

	defer func() {
		_ = client.Close()
	}()

	head, err := client.BlockNumber(ctx)
	if err != nil {
		return err
	}

	balance, err := client.Balance(ctx, address, evmkit.AtBlock(head))
	if err != nil {
		return err
	}

	_, err = fmt.Fprintf(out, "Chain %d, block %d\n%s has %s %s\n", client.ChainID(), head, address.Hex(), units.FormatEther(balance), client.Chain().Currency)

	return err
}
