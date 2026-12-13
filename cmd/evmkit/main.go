// Command evmkit generates bindings and inspects EVM RPCs and transactions.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strings"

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
	root.SetArgs(normalizeLegacyFlags(root, args))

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

	root.AddCommand(newGenCommand(), newDoctorCommand(), newTxCommand(), newJournalCommand())

	return root
}

// normalizeLegacyFlags keeps the documented single-dash long flags accepted by
// the old CLI. Short flags and values are left for Cobra to parse.
func normalizeLegacyFlags(root *cobra.Command, args []string) []string {
	cmd, _, err := root.Find(args)
	if err != nil {
		return args
	}

	flags, inherited := cmd.Flags(), cmd.InheritedFlags()

	normalized := slices.Clone(args)

	for i := 0; i < len(normalized); i++ {
		arg := normalized[i]
		if arg == "--" {
			break
		}

		name, isFlag := strings.CutPrefix(arg, "-")
		if !isFlag {
			continue
		}

		name, long := strings.CutPrefix(name, "-")
		name, _, inline := strings.Cut(name, "=")

		flag := flags.Lookup(name)
		if flag == nil {
			flag = inherited.Lookup(name)
		}

		if flag == nil {
			continue
		}

		if !long && len(name) > 1 {
			normalized[i] = "-" + arg
		}

		if !inline && flag.NoOptDefVal == "" {
			i++
		}
	}

	return normalized
}
