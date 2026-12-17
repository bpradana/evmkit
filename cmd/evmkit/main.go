// Command evmkit generates bindings and inspects EVM RPCs and transactions.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"

	"github.com/spf13/cobra"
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
	root := newRootCommand()
	root.SetArgs(args)

	return root.ExecuteContext(ctx)
}

func newRootCommand() *cobra.Command {
	root := &cobra.Command{
		Use:           "evmkit",
		Short:         "Work with EVM chains, transactions, and contract bindings",
		SilenceErrors: true,
		SilenceUsage:  true,
		Args:          cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return fmt.Errorf("a subcommand is required; see %s --help", cmd.CommandPath())
		},
	}

	root.PersistentFlags().String("config", "", "Project configuration path")
	root.AddCommand(newConfigCommand(), newDeploymentsCommand(), newExplainCommand(), newContractsCommand())
	root.AddCommand(newInitCommand(), newDevCommand(), newGenCommand(), newDoctorCommand(), newTxCommand(), newJournalCommand(), newIndexerCommand(), newBalanceCommand(), newCallCommand(), newABICommand(), newSelectorCommand(), newNonceCommand(), newStorageCommand(), newReceiptCommand(), newSendCommand())

	return root
}
