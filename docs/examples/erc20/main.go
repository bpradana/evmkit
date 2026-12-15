// Command erc20 reads a token balance and formats it in token units.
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
	"github.com/bpradana/evmkit/tokens"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := run(ctx, os.Stdout, os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, out io.Writer, args []string, opts ...evmkit.Option) error {
	if len(args) != 2 || os.Getenv("EVM_RPC") == "" {
		return errors.New("set EVM_RPC and pass the token contract and owner addresses")
	}

	tokenAddress, err := evmkit.ParseAddress(args[0])
	if err != nil {
		return fmt.Errorf("token address: %w", err)
	}

	owner, err := evmkit.ParseAddress(args[1])
	if err != nil {
		return fmt.Errorf("owner address: %w", err)
	}

	options := append([]evmkit.Option{evmkit.WithReadOnly()}, opts...)

	client, err := evmkit.Dial(ctx, os.Getenv("EVM_RPC"), options...)
	if err != nil {
		return err
	}

	defer func() {
		_ = client.Close()
	}()

	token := tokens.NewERC20(client, tokenAddress)

	balance, err := token.BalanceOf(ctx, owner)
	if err != nil {
		return fmt.Errorf("read token balance: %w", err)
	}

	formatted, err := token.Format(ctx, balance)
	if err != nil {
		return fmt.Errorf("format token balance: %w", err)
	}

	symbol, err := token.Symbol(ctx)
	if err != nil {
		return fmt.Errorf("read token symbol: %w", err)
	}

	_, err = fmt.Fprintf(out, "Chain %d, token %s\n%s has %s %s\n", client.ChainID(), tokenAddress.Hex(), owner.Hex(), formatted, symbol)

	return err
}
