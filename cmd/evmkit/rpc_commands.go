package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	gethrpc "github.com/ethereum/go-ethereum/rpc"
	"github.com/spf13/cobra"
)

func newNonceCommand() *cobra.Command {
	var flags readFlags

	cmd := &cobra.Command{
		Use:   "nonce ADDRESS",
		Short: "Read the next nonce at a block or in pending state",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			address, err := readAddress(args[0])
			if err != nil {
				return err
			}

			return withReadRPC(cmd, flags.rpc, func(ctx context.Context, c *evmkit.Client) error {
				nonce, err := c.Nonce(ctx, address, flags.blockRef())
				if err != nil {
					return err
				}

				_, err = fmt.Fprintln(cmd.OutOrStdout(), nonce)

				return err
			})
		},
	}
	flags.flags(cmd)
	flags.block = "pending"
	cmd.Flags().Lookup("block").DefValue = "pending"

	return cmd
}

func newReceiptCommand() *cobra.Command {
	var endpoint string

	cmd := &cobra.Command{
		Use:   "receipt HASH",
		Short: "Read a mined transaction receipt as JSON",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var hash common.Hash
			if err := hash.UnmarshalText([]byte(args[0])); err != nil {
				return err
			}

			return withReadRPC(cmd, endpoint, func(ctx context.Context, c *evmkit.Client) error {
				receipt, err := c.Receipt(ctx, hash)
				if err != nil {
					return err
				}

				return writeJSON(cmd.OutOrStdout(), receipt)
			})
		},
	}
	cmd.Flags().StringVar(&endpoint, "rpc", os.Getenv("EVM_RPC"), "RPC URL")

	return cmd
}

func newStorageCommand() *cobra.Command {
	var flags readFlags

	cmd := &cobra.Command{
		Use:   "storage ADDRESS SLOT",
		Short: "Read a 32-byte storage word",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			address, err := readAddress(args[0])
			if err != nil {
				return err
			}

			text := args[1]

			base := 10
			if strings.HasPrefix(strings.ToLower(text), "0x") {
				text, base = text[2:], 16
			}

			index, ok := new(big.Int).SetString(text, base)
			if !ok || index.Sign() < 0 || index.BitLen() > 256 {
				return errors.New("storage: slot must be a uint256")
			}

			var block any = flags.blockRef()
			if hash, ok := strings.CutPrefix(string(flags.blockRef()), "hash:"); ok {
				block = gethrpc.BlockNumberOrHashWithHash(common.HexToHash(hash), false)
			}

			return withReadRPC(cmd, flags.rpc, func(ctx context.Context, c *evmkit.Client) error {
				var word common.Hash
				if err := c.RPC().CallContext(ctx, &word, "eth_getStorageAt", address, hexutil.EncodeBig(index), block); err != nil {
					return err
				}

				_, err := fmt.Fprintln(cmd.OutOrStdout(), word.Hex())

				return err
			})
		},
	}
	flags.flags(cmd)

	return cmd
}

func withReadRPC(cmd *cobra.Command, endpoint string, run func(context.Context, *evmkit.Client) error) error {
	ctx, cancel := context.WithTimeout(cmd.Context(), 30*time.Second)
	defer cancel()

	client, err := evmkit.Dial(ctx, endpoint, evmkit.WithReadOnly())
	if err != nil {
		return err
	}
	defer func() {
		_ = client.Close()
	}()

	return run(ctx, client)
}

func newSendCommand() *cobra.Command {
	var endpoint, chain, value, input, keyEnv string

	var wait bool

	cmd := &cobra.Command{
		Use:   "send ADDRESS",
		Short: "Sign and send native value or hex calldata",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return commandSend(cmd, args[0], endpoint, chain, value, input, keyEnv, wait)
		},
	}
	flags := cmd.Flags()
	flags.StringVar(&endpoint, "rpc", os.Getenv("EVM_RPC"), "RPC URL")
	flags.StringVar(&chain, "chain", "", "Expected chain preset or numeric ID")
	flags.StringVar(&value, "value", "0", "Native value in wei")
	flags.StringVar(&input, "data", "0x", "Hex calldata")
	flags.StringVar(&keyEnv, "key-env", "EVM_PRIVATE_KEY", "Environment variable holding the private key")
	flags.BoolVar(&wait, "wait", false, "Wait for the chain preset's confirmations")

	return cmd
}

func commandSend(cmd *cobra.Command, recipient, endpoint, chainName, value, input, keyEnv string, wait bool) error {
	address, err := readAddress(recipient)
	if err != nil || address == (common.Address{}) {
		return evmkit.ErrInvalidAddress
	}

	chain, err := generatorChain(chainName)
	if err != nil {
		return err
	}

	amount, ok := new(big.Int).SetString(value, 10)
	if !ok || amount.Sign() < 0 || amount.BitLen() > 256 {
		return errors.New("send: value must be a decimal uint256 in wei")
	}

	data, err := hexutil.Decode(input)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(cmd.Context(), 2*time.Minute)
	defer cancel()

	options := []evmkit.Option{evmkit.WithChain(chain)}
	if endpoint != "" {
		options = append(options, evmkit.WithRPC(endpoint))
	}

	client, err := evmkit.New(ctx, options...)
	if err != nil {
		return err
	}
	defer func() {
		_ = client.Close()
	}()

	signer, err := evmkit.PrivateKeyFromEnv(keyEnv)
	if err != nil {
		return err
	}

	pending := client.WithSigner(signer).Send(ctx, evmkit.Tx{
		To:    address,
		Value: amount,
		Data:  data,
	})

	hash, err := pending.Hash()
	if hash != (common.Hash{}) {
		if _, writeErr := fmt.Fprintln(cmd.OutOrStdout(), hash.Hex()); writeErr != nil {
			return errors.Join(err, writeErr)
		}
	}

	if err != nil || !wait {
		return err
	}

	receipt, err := pending.Wait(ctx)
	if err != nil {
		return err
	}

	return writeJSON(cmd.OutOrStdout(), receipt)
}

func writeJSON(out io.Writer, value any) error {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")

	return encoder.Encode(value)
}

func newSelectorLookupCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "lookup SELECTOR",
		Short: "Look up candidate signatures at 4byte.directory",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client := &http.Client{
				Timeout: 15 * time.Second,
			}

			return lookupSelector(cmd.Context(), cmd.OutOrStdout(), client, args[0])
		},
	}
}

func lookupSelector(ctx context.Context, out io.Writer, client *http.Client, value string) error {
	selector, err := hexutil.Decode(value)
	if err != nil || len(selector) != 4 {
		return errors.New("selector: expected four hex-encoded bytes")
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://www.4byte.directory/api/v1/signatures/?hex_signature="+hexutil.Encode(selector), nil)
	if err != nil {
		return err
	}

	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer func() {
		_ = response.Body.Close()
	}()

	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("selector: 4byte returned HTTP %d", response.StatusCode)
	}

	var reply struct {
		Results []struct {
			Text string `json:"text_signature"`
		}
	}

	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&reply); err != nil {
		return err
	}

	if len(reply.Results) == 0 {
		return fmt.Errorf("selector: no signatures found for %s", value)
	}

	for _, item := range reply.Results {
		if _, err := fmt.Fprintln(out, item.Text); err != nil {
			return err
		}
	}

	return nil
}
