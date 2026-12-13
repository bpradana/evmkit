// Command evmkit generates bindings and inspects EVM RPCs and transactions.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "evmkit:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: evmkit <gen|doctor|tx|journal> [flags]")
	}

	switch args[0] {
	case "gen":
		return generate(ctx, args[1:])
	case "doctor":
		return doctor(ctx, args[1:])
	case "journal":
		return manageJournal(ctx, args[1:])
	case "tx":
		return inspectTx(ctx, args[1:])
	case "-h", "--help", "help":
		fmt.Println("Usage: evmkit <gen|doctor|tx|journal> [flags]")
		return nil
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}
