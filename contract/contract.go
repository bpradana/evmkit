// Package contract binds runtime ABIs to evmkit clients and wallets.
package contract

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"reflect"
	"strings"

	"github.com/bpradana/evmkit"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
)

// Contract is an address with a parsed ABI.
type Contract struct {
	client  *evmkit.Client
	address common.Address
	abi     abi.ABI
}

// FromABI accepts an ABI array, an artifact with an ABI property, or an array
// of simple Solidity function declarations.
func FromABI(client *evmkit.Client, address common.Address, source string) (*Contract, error) {
	if client == nil {
		return nil, errors.New("contract: client is nil")
	}

	spec, err := ParseABI(strings.NewReader(source))
	if err != nil {
		return nil, err
	}

	for _, e := range spec.Errors {
		selector := [4]byte(e.ID[:4])
		client.RegisterRevert(selector, func(input []byte) error {
			values, err := e.Inputs.Unpack(input)
			if err != nil {
				return err
			}

			return &CustomError{
				Name: e.Name,
				Args: values,
			}
		})
	}

	return &Contract{
		client,
		address,
		spec,
	}, nil
}

// MustFromABI parses a fixed ABI and panics if it is invalid.
func MustFromABI(client *evmkit.Client, address common.Address, source string) *Contract {
	c, err := FromABI(client, address, source)
	if err != nil {
		panic(err)
	}

	return c
}

// ParseABI parses JSON ABI, artifact JSON, or simple function declarations.
func ParseABI(input io.Reader) (abi.ABI, error) {
	data, err := io.ReadAll(input)
	if err != nil {
		return abi.ABI{}, err
	}

	trim := strings.TrimSpace(string(data))
	if strings.HasPrefix(trim, "{") {
		var artifact struct {
			ABI json.RawMessage `json:"abi"`
		}
		if err = json.Unmarshal(data, &artifact); err != nil {
			return abi.ABI{}, err
		}

		data = artifact.ABI
	}

	var signatures []string
	if err = json.Unmarshal(data, &signatures); err == nil && len(signatures) > 0 {
		data, err = parseSignatures(signatures)
		if err != nil {
			return abi.ABI{}, err
		}
	}

	return abi.JSON(strings.NewReader(string(data)))
}

// Address returns the contract address.
func (c *Contract) Address() common.Address {
	return c.address
}

// Pack encodes the method selector and arguments.
func (c *Contract) Pack(method string, args ...any) ([]byte, error) {
	if _, ok := c.abi.Methods[method]; !ok {
		return nil, fmt.Errorf("contract: method %q absent from ABI", method)
	}

	return c.abi.Pack(method, args...)
}

// Call executes a method at the latest block and decodes its result as T.
func Call[T any](ctx context.Context, c *Contract, method string, args ...any) (T, error) {
	return CallAt[T](ctx, c, evmkit.Latest, method, args...)
}

// AddCall queues a typed contract read in a Multicall batch. Use the returned
// value with the results of Multi.Do to decode the output.
func AddCall[T any](batch *evmkit.Multi, c *Contract, method string, args ...any) evmkit.MultiValue[T] {
	if m, ok := c.abi.Methods[method]; !ok || !m.IsConstant() {
		return evmkit.RejectedMultiValue[T](fmt.Errorf("contract: %q is not a read method", method))
	}

	data, err := c.Pack(method, args...)
	if err != nil {
		return evmkit.RejectedMultiValue[T](err)
	}

	return evmkit.AddMulti(batch, c.Address(), data, func(output []byte) (T, error) {
		return Decode[T](c, method, output)
	})
}

// CallAt executes a method at a selected block and decodes its result as T.
func CallAt[T any](ctx context.Context, c *Contract, at evmkit.BlockRef, method string, args ...any) (T, error) {
	var zero T

	data, err := c.Pack(method, args...)
	if err != nil {
		return zero, err
	}

	output, err := c.client.Call(ctx, evmkit.Call{
		To:   &c.address,
		Data: data,
	}, at)
	if err != nil {
		return zero, err
	}

	return Decode[T](c, method, output)
}

// Decode decodes ABI output into T. Struct fields match output names before
// remaining values are assigned in field order.
func Decode[T any](c *Contract, method string, output []byte) (T, error) {
	var result T

	m, ok := c.abi.Methods[method]
	if !ok {
		return result, fmt.Errorf("contract: method %q absent from ABI", method)
	}

	values, err := m.Outputs.Unpack(output)
	if err != nil {
		return result, err
	}

	dest := reflect.ValueOf(&result).Elem()
	if len(values) == 1 {
		src := reflect.ValueOf(values[0])
		if dest.Kind() != reflect.Struct || src.Type().AssignableTo(dest.Type()) {
			err = assign(dest, src, method)
			return result, err
		}

		if src.Kind() == reflect.Struct {
			inputs := make(abi.Arguments, src.NumField())

			fields := make([]any, src.NumField())
			for i := range inputs {
				inputs[i].Name = src.Type().Field(i).Name
				fields[i] = src.Field(i).Interface()
			}

			err = assignStruct(dest, inputs, fields)

			return result, err
		}
	}

	if dest.Kind() != reflect.Struct {
		return result, &evmkit.DecodeError{
			Field:    method,
			Expected: dest.Type().String(),
			Actual:   fmt.Sprintf("%d ABI values", len(values)),
		}
	}

	err = assignStruct(dest, m.Outputs, values)

	return result, err
}

func assignStruct(dest reflect.Value, arguments abi.Arguments, values []any) error {
	assigned := make(map[int]bool)

	indexes := make([]int, len(values))
	for i, arg := range arguments {
		indexes[i] = -1

		if arg.Name == "" {
			continue
		}

		for j := 0; j < dest.NumField(); j++ {
			field := dest.Type().Field(j)
			if assigned[j] || !dest.Field(j).CanSet() {
				continue
			}

			tag := field.Tag.Get("abi")
			if tag == arg.Name || tag == "" && strings.EqualFold(field.Name, abi.ToCamelCase(arg.Name)) {
				indexes[i] = j
				assigned[j] = true

				break
			}
		}
	}

	for i, value := range values {
		index := indexes[i]
		if index < 0 {
			for j := 0; j < dest.NumField(); j++ {
				if !assigned[j] && dest.Field(j).CanSet() {
					index = j
					assigned[j] = true

					break
				}
			}
		}

		if index < 0 {
			return &evmkit.DecodeError{
				Field:    arguments[i].Name,
				Expected: dest.Type().String(),
				Actual:   fmt.Sprintf("%T", value),
			}
		}

		if err := assign(dest.Field(index), reflect.ValueOf(value), dest.Type().Field(index).Name); err != nil {
			return err
		}
	}

	return nil
}

func assign(dest, src reflect.Value, field string) error {
	if src.IsValid() && src.Type().AssignableTo(dest.Type()) {
		dest.Set(src)
		return nil
	}

	actual := "<nil>"
	if src.IsValid() {
		actual = src.Type().String()
	}

	return &evmkit.DecodeError{
		Field:    field,
		Expected: dest.Type().String(),
		Actual:   actual,
	}
}

// Write ABI-encodes a wallet transaction with zero native value.
func Write(ctx context.Context, c *Contract, w *evmkit.Wallet, method string, args []any, opts ...evmkit.TxOption) (*evmkit.Pending, error) {
	return c.Method(method, args...).Send(ctx, w, opts...)
}

// WriteValue ABI-encodes a wallet transaction with an optional native value.
func WriteValue(ctx context.Context, c *Contract, w *evmkit.Wallet, value *big.Int, method string, args []any, opts ...evmkit.TxOption) (*evmkit.Pending, error) {
	return c.Method(method, args...).SendValue(ctx, w, value, opts...)
}

// MethodCall is an ABI-encoded call ready to submit through a wallet.
type MethodCall struct {
	to   common.Address
	data []byte
	err  error
}

// Method ABI-encodes a method and its arguments for submission.
func (c *Contract) Method(name string, args ...any) MethodCall {
	data, err := c.Pack(name, args...)

	return MethodCall{
		to:   c.address,
		data: data,
		err:  err,
	}
}

// Send submits the method call with zero native value.
func (m MethodCall) Send(ctx context.Context, w *evmkit.Wallet, opts ...evmkit.TxOption) (*evmkit.Pending, error) {
	return m.SendValue(ctx, w, nil, opts...)
}

// SendValue submits the method call with the supplied native value in wei.
func (m MethodCall) SendValue(ctx context.Context, w *evmkit.Wallet, value *big.Int, opts ...evmkit.TxOption) (*evmkit.Pending, error) {
	if m.err != nil {
		return nil, m.err
	}

	return w.Send(ctx, evmkit.Tx{
		To:    m.to,
		Value: value,
		Data:  m.data,
	}, opts...)
}

// CustomError contains a decoded error from an ABI registered on a client.
type CustomError struct {
	Name string
	Args []any
}

// Error renders its Solidity name and arguments.
func (e *CustomError) Error() string {
	return fmt.Sprintf("%s%v", e.Name, e.Args)
}

// RegisterError adds a generated error decoder for a named ABI error.
// T is a struct whose pointer implements error.
func RegisterError[T any](c *Contract, name string) {
	item, ok := c.abi.Errors[name]
	if !ok {
		return
	}

	c.client.RegisterRevert([4]byte(item.ID[:4]), func(raw []byte) error {
		var decoded T

		values, err := item.Inputs.Unpack(raw)
		if err != nil {
			return err
		}

		if err = assignStruct(reflect.ValueOf(&decoded).Elem(), item.Inputs, values); err != nil {
			return err
		}

		if decodedError, ok := any(&decoded).(error); ok {
			return decodedError
		}

		return &CustomError{
			Name: item.Name,
			Args: values,
		}
	})
}
