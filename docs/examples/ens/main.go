// Command ens resolves an ASCII ENS name using Ethereum mainnet.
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
	"github.com/bpradana/evmkit/chains"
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
		return errors.New("set EVM_RPC to an Ethereum mainnet endpoint and pass an ENS name")
	}

	options := append([]evmkit.Option{evmkit.WithChain(chains.Ethereum()), evmkit.WithReadOnly()}, opts...)

	client, err := evmkit.Dial(ctx, os.Getenv("EVM_RPC"), options...)
	if err != nil {
		return err
	}

	defer func() {
		_ = client.Close()
	}()

	address, err := client.ENS(ctx, args[0])
	if err != nil {
		return err
	}

	_, err = fmt.Fprintf(out, "%s %s\n", args[0], address.Hex())

	return err
}
