package evmkit

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const (
	// ErrInvalidAddress reports invalid address input or an unresolved ENS name.
	ErrInvalidAddress = ErrorCode("invalid address")
	// ErrMissingRecipient reports a zero recipient outside contract deployment.
	ErrMissingRecipient = ErrorCode("missing recipient")
	// ErrWrongChain reports a chain ID mismatch.
	ErrWrongChain = ErrorCode("wrong chain")
	// ErrReadOnly reports an attempt to write in read-only mode.
	ErrReadOnly = ErrorCode("client is read-only")
	// ErrInsufficientFunds reports a balance below the maximum transaction cost.
	ErrInsufficientFunds = ErrorCode("insufficient funds")
	// ErrKeyReused reports a different payload using an existing idempotency key.
	ErrKeyReused = ErrorCode("idempotency key used for a different payload")
	// ErrNonceTooLow reports that the node has moved past a nonce.
	ErrNonceTooLow = ErrorCode("nonce too low")
	// ErrUnderpriced reports that a node rejected the offered fee.
	ErrUnderpriced = ErrorCode("transaction underpriced")
	// ErrMaxFeeExceeded reports that the fee cap prevents a send.
	ErrMaxFeeExceeded = ErrorCode("maximum fee exceeded")
	// ErrReverted reports an EVM execution revert.
	ErrReverted = ErrorCode("execution reverted")
	// ErrReplaced reports that a different transaction consumed the nonce.
	ErrReplaced = ErrorCode("transaction replaced")
	// ErrAlreadyMined reports that a receipt already exists.
	ErrAlreadyMined = ErrorCode("transaction already mined")
	// ErrBroadcastUnknown reports that a signed transaction may still land.
	ErrBroadcastUnknown = ErrorCode("broadcast outcome unknown")
	// ErrJournal reports a send journal failure.
	ErrJournal = ErrorCode("send journal failure")
	// ErrRateLimited reports an RPC quota error.
	ErrRateLimited = ErrorCode("RPC rate limited")
	// ErrUnavailable reports a transient RPC failure.
	ErrUnavailable = ErrorCode("RPC unavailable")
	// ErrNotFound reports an absent block, receipt, or transaction.
	ErrNotFound = ErrorCode("not found")
	// ErrClosed reports that the client has been closed.
	ErrClosed = ErrorCode("client closed")
)

// ErrorCode is a stable, comparable evmkit error.
type ErrorCode string

// Error returns the message for this code.
func (e ErrorCode) Error() string {
	return string(e)
}

// IsRetryable reports whether a transient RPC failure may succeed on retry.
func IsRetryable(err error) bool {
	return !errors.Is(err, ErrBroadcastUnknown) && (errors.Is(err, ErrUnavailable) || errors.Is(err, ErrRateLimited))
}

// ConfigError contains all validation problems, in field order.
type ConfigError struct {
	Problems []string
}

// Error returns the combined validation problems.
func (e *ConfigError) Error() string {
	return "evmkit: invalid config: " + strings.Join(e.Problems, "; ")
}

// RPCError describes a provider failure. Endpoint excludes URL credentials.
type RPCError struct {
	Code     int
	Message  string
	Method   string
	Endpoint string
	Data     json.RawMessage
	cause    error
}

// Error returns the operation and classification without printing provider data.
func (e *RPCError) Error() string {
	if e.cause != nil {
		return fmt.Sprintf("evmkit: %s at %s: %v (RPC code %d)", e.Method, e.Endpoint, e.cause, e.Code)
	}

	return fmt.Sprintf("evmkit: %s at %s: RPC error %d", e.Method, e.Endpoint, e.Code)
}

// Unwrap returns the classified provider failure.
func (e *RPCError) Unwrap() error {
	return e.cause
}

// RevertError carries decoded EVM revert data.
type RevertError struct {
	Reason    string
	Selector  [4]byte
	Data      []byte
	Simulated bool
	Trace     json.RawMessage
	Custom    error
}

// Error returns a readable reason when the node supplied revert data.
func (e *RevertError) Error() string {
	if e.Reason == "" {
		return "evmkit: execution reverted"
	}

	return "evmkit: execution reverted: " + e.Reason
}

// Unwrap exposes both ErrReverted and an available typed custom error.
func (e *RevertError) Unwrap() []error {
	if e.Custom == nil {
		return []error{ErrReverted}
	}

	return []error{ErrReverted, e.Custom}
}

// DecodeError describes a mismatch between ABI data and a Go destination.
type DecodeError struct {
	Field    string
	Expected string
	Actual   string
}

// Error names the field and its expected and actual types.
func (e *DecodeError) Error() string {
	return fmt.Sprintf("evmkit: decode %s: expected %s, got %s", e.Field, e.Expected, e.Actual)
}
