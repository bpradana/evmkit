package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"reflect"
	"strconv"
	"strings"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/contract"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/spf13/cobra"
)

type readFlags struct {
	rpc   string
	block string
}

func (f *readFlags) flags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&f.rpc, "rpc", os.Getenv("EVM_RPC"), "RPC URL")
	cmd.Flags().StringVar(&f.block, "block", "latest", "Block tag, number, or hash")
}

func (f *readFlags) blockRef() evmkit.BlockRef {
	if n, err := strconv.ParseUint(f.block, 10, 64); err == nil {
		return evmkit.AtBlock(n)
	}

	if h, err := hexutil.Decode(f.block); err == nil && len(h) == common.HashLength {
		return evmkit.AtHash(common.BytesToHash(h))
	}

	return evmkit.BlockRef(f.block)
}

func readAddress(value string) (common.Address, error) {
	if !common.IsHexAddress(value) {
		return common.Address{}, errors.New("expected a hexadecimal Ethereum address")
	}

	return common.HexToAddress(value), nil
}

func newBalanceCommand() *cobra.Command {
	var flags readFlags

	cmd := &cobra.Command{
		Use:   "balance ADDRESS",
		Short: "Read an account's native balance in wei",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			addr, err := readAddress(args[0])
			if err != nil {
				return err
			}

			client, err := evmkit.Dial(cmd.Context(), flags.rpc, evmkit.WithReadOnly())
			if err != nil {
				return err
			}
			defer func() {
				_ = client.Close()
			}()

			balance, err := client.Balance(cmd.Context(), addr, flags.blockRef())
			if err != nil {
				return err
			}

			_, err = fmt.Fprintln(cmd.OutOrStdout(), balance)

			return err
		},
	}
	flags.flags(cmd)

	return cmd
}

func newCallCommand() *cobra.Command {
	var flags readFlags

	var path string

	cmd := &cobra.Command{
		Use:   "call ADDRESS METHOD [ARG...]",
		Short: "Execute an ABI method as a read-only call",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			addr, err := readAddress(args[0])
			if err != nil {
				return err
			}

			spec, err := readABI(path)
			if err != nil {
				return err
			}

			method, payload, err := encodeMethod(spec, args[1], args[2:])
			if err != nil {
				return err
			}

			client, err := evmkit.Dial(cmd.Context(), flags.rpc, evmkit.WithReadOnly())
			if err != nil {
				return err
			}
			defer func() {
				_ = client.Close()
			}()

			output, err := client.Call(cmd.Context(), evmkit.Call{
				To:   &addr,
				Data: payload,
			}, flags.blockRef())
			if err != nil {
				return err
			}

			return printABIOutput(cmd, method, output)
		},
	}
	flags.flags(cmd)
	cmd.Flags().StringVar(&path, "abi", "", "ABI JSON or artifact")

	return cmd
}

func newSelectorCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "selector SIGNATURE",
		Short: "Print the selector for a Solidity function signature",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			decl, err := abi.ParseSelector(strings.TrimSpace(args[0]))
			if err != nil {
				return err
			}

			inputs := make(abi.Arguments, len(decl.Inputs))
			for i, input := range decl.Inputs {
				kind, err := abi.NewType(input.Type, input.InternalType, input.Components)
				if err != nil {
					return err
				}

				inputs[i].Type = kind
			}

			method := abi.NewMethod(decl.Name, decl.Name, abi.Function, "", false, false, inputs, nil)
			_, err = fmt.Fprintln(cmd.OutOrStdout(), hexutil.Encode(method.ID))

			return err
		},
	}

	cmd.AddCommand(newSelectorLookupCommand())

	return cmd
}

func newABICommand() *cobra.Command {
	var path string

	group := &cobra.Command{
		Use:   "abi",
		Short: "Encode calldata and decode return or revert data",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	group.PersistentFlags().StringVar(&path, "abi", "", "ABI JSON or artifact")

	group.AddCommand(
		&cobra.Command{
			Use:   "encode METHOD [ARG...]",
			Short: "Encode method calldata",
			Args:  cobra.MinimumNArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				spec, err := readABI(path)
				if err != nil {
					return err
				}

				_, data, err := encodeMethod(spec, args[0], args[1:])
				if err != nil {
					return err
				}

				_, err = fmt.Fprintln(cmd.OutOrStdout(), hexutil.Encode(data))

				return err
			},
		},
		&cobra.Command{
			Use:   "decode METHOD DATA",
			Short: "Decode ABI return data",
			Args:  cobra.ExactArgs(2),
			RunE: func(cmd *cobra.Command, args []string) error {
				spec, err := readABI(path)
				if err != nil {
					return err
				}

				method, err := abiMethod(spec, args[0])
				if err != nil {
					return err
				}

				data, err := hexutil.Decode(args[1])
				if err != nil {
					return err
				}

				return printABIOutput(cmd, method, data)
			},
		},
		&cobra.Command{
			Use:   "revert DATA",
			Short: "Decode standard or ABI-defined revert data",
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return printRevert(cmd, path, args[0])
			},
		},
	)

	return group
}

func readABI(path string) (abi.ABI, error) {
	if path == "" {
		return abi.ABI{}, errors.New("--abi is required")
	}

	file, err := os.Open(path)
	if err != nil {
		return abi.ABI{}, err
	}
	defer func() {
		_ = file.Close()
	}()

	return contract.ParseABI(file)
}

func abiMethod(spec abi.ABI, name string) (abi.Method, error) {
	if method, ok := spec.Methods[name]; ok {
		return method, nil
	}

	for _, method := range spec.Methods {
		if method.Sig == name {
			return method, nil
		}
	}

	return abi.Method{}, fmt.Errorf("method %q is absent from the ABI", name)
}

func encodeMethod(spec abi.ABI, name string, inputs []string) (abi.Method, []byte, error) {
	method, err := abiMethod(spec, name)
	if err != nil {
		return method, nil, err
	}

	if len(inputs) != len(method.Inputs) {
		return method, nil, fmt.Errorf("%s expects %d arguments, got %d", method.Sig, len(method.Inputs), len(inputs))
	}

	args := make([]any, len(inputs))
	for i, input := range inputs {
		kind := method.Inputs[i].Type

		var value any = input

		switch kind.T {
		case abi.TupleTy, abi.ArrayTy, abi.SliceTy:
			reader := json.NewDecoder(strings.NewReader(input))
			reader.UseNumber()

			if err := reader.Decode(&value); err != nil {
				return method, nil, fmt.Errorf("argument %d: %w", i+1, err)
			}

			var trailing any
			if err := reader.Decode(&trailing); err != io.EOF {
				return method, nil, fmt.Errorf("argument %d contains trailing JSON", i+1)
			}
		}

		converted, err := abiInput(kind, value)
		if err != nil {
			return method, nil, fmt.Errorf("argument %d (%s): %w", i+1, kind, err)
		}

		args[i] = converted.Interface()
	}

	data, err := spec.Pack(method.Name, args...)

	return method, data, err
}

func abiInput(kind abi.Type, input any) (reflect.Value, error) {
	switch kind.T {
	case abi.TupleTy, abi.ArrayTy, abi.SliceTy:
		return abiCollection(kind, input)
	}

	raw, ok := input.(string)
	if !ok {
		switch value := input.(type) {
		case json.Number:
			raw = value.String()
		case bool:
			raw = strconv.FormatBool(value)
		default:
			return reflect.Value{}, errors.New("expected a scalar value")
		}
	}

	switch kind.T {
	case abi.StringTy:
		return reflect.ValueOf(raw), nil
	case abi.BoolTy:
		value, err := strconv.ParseBool(raw)
		return reflect.ValueOf(value), err
	case abi.AddressTy:
		value, err := readAddress(raw)
		return reflect.ValueOf(value), err
	case abi.IntTy, abi.UintTy:
		return abiInteger(kind, raw)
	case abi.BytesTy, abi.FixedBytesTy, abi.FunctionTy:
		bytes, err := hexutil.Decode(raw)
		if err != nil || kind.T == abi.BytesTy {
			return reflect.ValueOf(bytes), err
		}

		value := reflect.New(kind.GetType()).Elem()
		if len(bytes) != value.Len() {
			return reflect.Value{}, fmt.Errorf("expected %d bytes", value.Len())
		}

		reflect.Copy(value, reflect.ValueOf(bytes))

		return value, nil
	default:
		return reflect.Value{}, fmt.Errorf("unsupported ABI type %s", kind)
	}
}

func abiInteger(kind abi.Type, raw string) (reflect.Value, error) {
	base := 10
	if strings.HasPrefix(strings.ToLower(strings.TrimPrefix(raw, "-")), "0x") {
		base = 0
	}

	n, ok := new(big.Int).SetString(raw, base)
	if !ok {
		return reflect.Value{}, errors.New("expected a decimal or hexadecimal integer")
	}

	bits := kind.Size
	if kind.T == abi.IntTy {
		sign := new(big.Int).Lsh(big.NewInt(1), uint(bits-1))
		if n.Cmp(sign) >= 0 || n.Cmp(new(big.Int).Neg(sign)) < 0 {
			return reflect.Value{}, errors.New("signed integer is out of range")
		}
	} else if n.Sign() < 0 || n.BitLen() > bits {
		return reflect.Value{}, errors.New("unsigned integer is out of range")
	}

	value := reflect.New(kind.GetType()).Elem()
	switch value.Kind() {
	case reflect.Pointer:
		value.Set(reflect.ValueOf(n))
	case reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		value.SetInt(n.Int64())
	default:
		value.SetUint(n.Uint64())
	}

	return value, nil
}

func abiCollection(kind abi.Type, input any) (reflect.Value, error) {
	items, ok := input.([]any)
	if !ok {
		return reflect.Value{}, errors.New("expected a JSON array")
	}

	value := reflect.New(kind.GetType()).Elem()
	switch kind.T {
	case abi.TupleTy:
		if len(items) != len(kind.TupleElems) {
			return reflect.Value{}, fmt.Errorf("expected %d tuple elements", len(kind.TupleElems))
		}
	case abi.ArrayTy:
		if len(items) != kind.Size {
			return reflect.Value{}, fmt.Errorf("expected %d array elements", kind.Size)
		}
	case abi.SliceTy:
		value = reflect.MakeSlice(kind.GetType(), len(items), len(items))
	}

	for i, item := range items {
		elem := kind.Elem

		var dest reflect.Value

		if kind.T == abi.TupleTy {
			elem = kind.TupleElems[i]
			dest = value.Field(i)
		} else {
			dest = value.Index(i)
		}

		converted, err := abiInput(*elem, item)
		if err != nil {
			return reflect.Value{}, fmt.Errorf("element %d: %w", i+1, err)
		}

		dest.Set(converted)
	}

	return value, nil
}

func printABIOutput(cmd *cobra.Command, method abi.Method, data []byte) error {
	values, err := method.Outputs.Unpack(data)
	if err != nil {
		return err
	}

	return json.NewEncoder(cmd.OutOrStdout()).Encode(values)
}

func printRevert(cmd *cobra.Command, path, input string) error {
	data, err := hexutil.Decode(input)
	if err != nil {
		return err
	}

	if reason, err := abi.UnpackRevert(data); err == nil {
		_, err = fmt.Fprintln(cmd.OutOrStdout(), reason)
		return err
	}

	if len(data) < 4 || path == "" {
		return errors.New("unrecognized revert data; a custom error requires --abi")
	}

	spec, err := readABI(path)
	if err != nil {
		return err
	}

	abiError, err := spec.ErrorByID([4]byte(data[:4]))
	if err != nil {
		return err
	}

	args, err := abiError.Unpack(data)
	if err != nil {
		return err
	}

	return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{
		"error":     abiError.Sig,
		"arguments": args,
	})
}
