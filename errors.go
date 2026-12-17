package evmkit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

const (
	// ErrMissingKey reports an absent idempotency key.
	ErrMissingKey = ErrorCode("idempotency key is required")
	// ErrMissingTransaction reports an operation that requires a signed transaction.
	ErrMissingTransaction = ErrorCode("signed transaction is required")
	// ErrSignerMismatch reports a transaction signed by an unexpected account.
	ErrSignerMismatch = ErrorCode("transaction sender does not match wallet")
	// ErrMissingBatchResult reports a missing result from the typed call’s batch.
	ErrMissingBatchResult = ErrorCode("typed call has no batch result")
	// ErrInvalidRPCResponse reports a malformed or inconsistent RPC response.
	ErrInvalidRPCResponse = ErrorCode("invalid RPC response")
	// ErrInvalidSimulation reports invalid simulation input.
	ErrInvalidSimulation = ErrorCode("simulation requires at least one block")
	// ErrInvalidWaitOptions reports an invalid wait configuration.
	ErrInvalidWaitOptions = ErrorCode("invalid Wait options")
	// ErrInvalidFees reports an invalid fee configuration.
	ErrInvalidFees = ErrorCode("invalid fees")
	// ErrUnsupportedReplacement reports a transaction type the wallet cannot replace.
	ErrUnsupportedReplacement = ErrorCode("this transaction type cannot be replaced by Wallet")
	// ErrNonceExhausted reports an exhausted account or journal nonce.
	ErrNonceExhausted = ErrorCode("nonce exhausted")
	// ErrMissingBytecode reports empty contract initialization code.
	ErrMissingBytecode = ErrorCode("contract bytecode is empty")
	// ErrInvalidValue reports a transaction value outside uint256.
	ErrInvalidValue = ErrorCode("value must fit uint256")
	// ErrInvalidPrivateKey reports an unavailable or invalid private key.
	ErrInvalidPrivateKey = ErrorCode("invalid private key")
	// ErrSignerChangedTransaction reports a signer that changed a transaction’s payload or chain.
	ErrSignerChangedTransaction = ErrorCode("signer changed transaction payload or chain")
	// ErrMissingGasLimit reports a missing gas limit with estimation disabled.
	ErrMissingGasLimit = ErrorCode("set Tx.Gas when using NoEstimate")
	// ErrGasOverflow reports a gas estimate that cannot fit in uint64.
	ErrGasOverflow = ErrorCode("gas estimate overflow")
	// ErrInvalidBlock reports an invalid block selector.
	ErrInvalidBlock = ErrorCode("invalid block selector")

	// ErrNoSigner reports that a wallet has no signer.
	ErrNoSigner = ErrorCode("wallet has no signer")
	// ErrInvalidTypedTx reports invalid typed transaction fields.
	ErrInvalidTypedTx = ErrorCode("invalid typed transaction")
	// ErrMissingAuthorizations reports an empty set-code authorization list.
	ErrMissingAuthorizations = ErrorCode("missing set-code authorizations")
	// ErrInvalidAuthorization reports an invalid set-code authorization.
	ErrInvalidAuthorization = ErrorCode("invalid set-code authorization")
	// ErrInvalidBlobSidecar reports a missing or invalid blob sidecar.
	ErrInvalidBlobSidecar = ErrorCode("invalid blob sidecar")
	// ErrNonceMismatch reports a prepared nonce that differs from the allocator.
	ErrNonceMismatch = ErrorCode("prepared nonce does not match next wallet nonce")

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
	// ErrNonceConflict reports an attempt to reuse or skip a managed nonce.
	ErrNonceConflict = ErrorCode("managed nonce conflict")
	// ErrCommitUnknown reports that the store could not determine whether it committed.
	ErrCommitUnknown = ErrorCode("transaction store commit outcome unknown")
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
	// ErrBroadcastAcknowledged reports that broadcasting succeeded but recording it failed.
	ErrBroadcastAcknowledged = ErrorCode("broadcast acknowledged but not recorded")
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

// ErrorGuidance describes how to recover from a stable evmkit error.
type ErrorGuidance struct {
	Hint    string
	Retry   string
	DocsURL string
}

// Guidance returns recovery instructions and a link for a known ErrorCode.
func (e ErrorCode) Guidance() (ErrorGuidance, bool) {
	entry, ok := errorGuidance[e]

	return entry, ok
}

const errorReference = "https://github.com/bpradana/evmkit/blob/main/docs/errors.md#"

var errorGuidance = map[ErrorCode]ErrorGuidance{
	ErrMissingKey: {
		Hint:    "Supply the existing operation ID. Create a new ID only for an independent operation.",
		Retry:   "After fixing the input.",
		DocsURL: errorReference + "errmissingkey",
	},
	ErrMissingTransaction: {
		Hint:    "Provide a signed transaction or inspect the initial submission error.",
		Retry:   "After recovering the signed bytes.",
		DocsURL: errorReference + "errmissingtransaction",
	},
	ErrSignerMismatch: {
		Hint:    "Use the signer associated with the account that produced the signed transaction.",
		Retry:   "After correcting the signer.",
		DocsURL: errorReference + "errsignermismatch",
	},
	ErrMissingBatchResult: {
		Hint:    "Pass the results from the same Multi that queued the typed call.",
		Retry:   "After correcting the batch.",
		DocsURL: errorReference + "errmissingbatchresult",
	},
	ErrInvalidRPCResponse: {
		Hint:    "Try another provider and compare results. Check the signed hash before retrying a write.",
		Retry:   "Reads can be retried. Reconcile writes first.",
		DocsURL: errorReference + "errinvalidrpcresponse",
	},
	ErrInvalidSimulation: {
		Hint:    "Provide at least one block and verify that the node supports the requested simulation.",
		Retry:   "After fixing the request.",
		DocsURL: errorReference + "errinvalidsimulation",
	},
	ErrInvalidWaitOptions: {
		Hint:    "Check the wait interval and confirmation options.",
		Retry:   "Repeat Wait with corrected options.",
		DocsURL: errorReference + "errinvalidwaitoptions",
	},
	ErrInvalidFees: {
		Hint:    "Use one fee model and keep the EIP-1559 cap at or above the tip.",
		Retry:   "After fixing the fees.",
		DocsURL: errorReference + "errinvalidfees",
	},
	ErrUnsupportedReplacement: {
		Hint:    "Check the receipt or wait for the existing transaction.",
		Retry:   "Continue tracking the original hash.",
		DocsURL: errorReference + "errunsupportedreplacement",
	},
	ErrNonceExhausted: {
		Hint:    "Inspect the sender and journal. Use another funded account when the account nonce is exhausted.",
		Retry:   "Stop using the exhausted nonce range.",
		DocsURL: errorReference + "errnonceexhausted",
	},
	ErrMissingBytecode: {
		Hint:    "Provide the contract creation bytecode and append ABI-encoded constructor arguments.",
		Retry:   "After fixing the input.",
		DocsURL: errorReference + "errmissingbytecode",
	},
	ErrInvalidValue: {
		Hint:    "Use a non-negative value that fits uint256.",
		Retry:   "After fixing the input.",
		DocsURL: errorReference + "errinvalidvalue",
	},
	ErrInvalidPrivateKey: {
		Hint:    "Check that the signer key is configured as 32 hexadecimal bytes. Keep key material out of logs.",
		Retry:   "After fixing configuration.",
		DocsURL: errorReference + "errinvalidprivatekey",
	},
	ErrSignerChangedTransaction: {
		Hint:    "Stop using this signer and review its transaction serialization.",
		Retry:   "After fixing the signer.",
		DocsURL: errorReference + "errsignerchangedtransaction",
	},
	ErrMissingGasLimit: {
		Hint:    "Supply Tx.Gas or enable gas estimation.",
		Retry:   "After fixing the input.",
		DocsURL: errorReference + "errmissinggaslimit",
	},
	ErrGasOverflow: {
		Hint:    "Inspect the provider gas estimate and choose a valid gas limit.",
		Retry:   "After reconciling the estimate.",
		DocsURL: errorReference + "errgasoverflow",
	},
	ErrInvalidBlock: {
		Hint:    "Use a standard block tag, AtBlock, or AtHash.",
		Retry:   "After fixing the input.",
		DocsURL: errorReference + "errinvalidblock",
	},
	ErrNoSigner: {
		Hint:    "Bind a signer with Client.WithSigner before requesting a signature or send.",
		Retry:   "After configuring the wallet.",
		DocsURL: errorReference + "errnosigner",
	},
	ErrInvalidTypedTx: {
		Hint:    "Check the transaction type, chain, recipient, and typed fee fields.",
		Retry:   "After fixing the transaction.",
		DocsURL: errorReference + "errinvalidtypedtx",
	},
	ErrMissingAuthorizations: {
		Hint:    "Provide at least one signed EIP-7702 authorization.",
		Retry:   "After signing the authorization.",
		DocsURL: errorReference + "errmissingauthorizations",
	},
	ErrInvalidAuthorization: {
		Hint:    "Check the authorization chain, signature, and authority nonce.",
		Retry:   "After regenerating the authorization.",
		DocsURL: errorReference + "errinvalidauthorization",
	},
	ErrInvalidBlobSidecar: {
		Hint:    "Check the blobs, commitments, proofs, and versioned hashes.",
		Retry:   "After fixing the sidecar.",
		DocsURL: errorReference + "errinvalidblobsidecar",
	},
	ErrNonceMismatch: {
		Hint:    "Refresh the pending nonce and regenerate any authorization tied to it. Serialize submissions from the sender.",
		Retry:   "Reconcile the original operation before signing again.",
		DocsURL: errorReference + "errnoncemismatch",
	},
	ErrInvalidAddress: {
		Hint:    "Check the hex address or configure a working ENS resolver.",
		Retry:   "After fixing the address.",
		DocsURL: errorReference + "errinvalidaddress",
	},
	ErrMissingRecipient: {
		Hint:    "Set a nonzero recipient or use a contract deployment method.",
		Retry:   "After fixing the input.",
		DocsURL: errorReference + "errmissingrecipient",
	},
	ErrWrongChain: {
		Hint:    "Compare the RPC chain ID and configured preset.",
		Retry:   "After confirming the destination chain.",
		DocsURL: errorReference + "errwrongchain",
	},
	ErrReadOnly: {
		Hint:    "Check the client mode before submitting a write.",
		Retry:   "After intentionally selecting live mode.",
		DocsURL: errorReference + "errreadonly",
	},
	ErrInsufficientFunds: {
		Hint:    "Fund the sender for value, gas, and any L1 or blob fee.",
		Retry:   "After funding, using the original operation ID.",
		DocsURL: errorReference + "errinsufficientfunds",
	},
	ErrKeyReused: {
		Hint:    "Recover the original payload for this ID. Use a new ID only for a distinct operation.",
		Retry:   "Retry only with the original payload.",
		DocsURL: errorReference + "errkeyreused",
	},
	ErrNonceConflict: {
		Hint:    "Inspect the managed nonce and pending attempts. Use SpeedUp or Cancel to replace a signed attempt.",
		Retry:   "After resolving the nonce conflict.",
		DocsURL: errorReference + "errnonceconflict",
	},
	ErrNonceTooLow: {
		Hint:    "Reconcile the signed hash and pending nonce. Coordinate shared senders with nonce/redis. Give WalletPool a stable signer set.",
		Retry:   "Look up the original outcome before signing again.",
		DocsURL: errorReference + "errnoncetoolow",
	},
	ErrUnderpriced: {
		Hint:    "Check current base fees and the node’s replacement policy.",
		Retry:   "Resume the same operation with a sufficient fee.",
		DocsURL: errorReference + "errunderpriced",
	},
	ErrMaxFeeExceeded: {
		Hint:    "Check the configured cap and wait for lower fees or intentionally raise the cap.",
		Retry:   "After fees or policy change.",
		DocsURL: errorReference + "errmaxfeeexceeded",
	},
	ErrReverted: {
		Hint:    "Inspect the decoded error, transaction inputs, and current contract state.",
		Retry:   "After addressing the revert cause.",
		DocsURL: errorReference + "errreverted",
	},
	ErrReplaced: {
		Hint:    "Inspect the replacement receipt or check the finalized sender nonce if the winning hash is unknown.",
		Retry:   "Reconcile the original operation before starting another.",
		DocsURL: errorReference + "errreplaced",
	},
	ErrAlreadyMined: {
		Hint:    "Read the existing receipt.",
		Retry:   "Continue waiting for the existing transaction if more confirmations are needed.",
		DocsURL: errorReference + "erralreadymined",
	},
	ErrCommitUnknown: {
		Hint:    "Look up the original key or use the nonce and hash from CommitError. Do not create another operation.",
		Retry:   "Retry the same logical operation after reconciliation.",
		DocsURL: errorReference + "errcommitunknown",
	},
	ErrBroadcastAcknowledged: {
		Hint:    "Wait on the signed attempt and restore store connectivity. The provider acknowledged it.",
		Retry:   "Resume settlement tracking with the same attempt.",
		DocsURL: errorReference + "errbroadcastacknowledged",
	},
	ErrBroadcastUnknown: {
		Hint:    "Keep the operation ID and signed hash. Resume or rebroadcast the same signed transaction.",
		Retry:   "Retry the same journaled operation.",
		DocsURL: errorReference + "errbroadcastunknown",
	},
	ErrJournal: {
		Hint:    "Restore journal access and reconcile the signed transaction before continuing.",
		Retry:   "After restoring the journal, with the same operation ID.",
		DocsURL: errorReference + "errjournal",
	},
	ErrRateLimited: {
		Hint:    "Use backoff, lower request volume, or add another endpoint.",
		Retry:   "Reads can be retried. Preserve the operation ID for writes.",
		DocsURL: errorReference + "errratelimited",
	},
	ErrUnavailable: {
		Hint:    "Check endpoint connectivity and try a healthy provider with backoff.",
		Retry:   "Reads can be retried. Reconcile the signed hash for writes.",
		DocsURL: errorReference + "errunavailable",
	},
	ErrNotFound: {
		Hint:    "Check the network and hash. A newly submitted transaction may still be pending.",
		Retry:   "Repeat the lookup after a delay.",
		DocsURL: errorReference + "errnotfound",
	},
	ErrClosed: {
		Hint:    "Create a new open client. Use the original journal for recovery.",
		Retry:   "After opening the replacement client.",
		DocsURL: errorReference + "errclosed",
	},
}

// Hint returns a short operator action for recognized errors.
func Hint(err error) string {
	for _, code := range []ErrorCode{ErrCommitUnknown, ErrBroadcastUnknown, ErrBroadcastAcknowledged} {
		if errors.Is(err, code) {
			hint, _ := code.Guidance()
			return hint.Hint
		}
	}

	var revert *RevertError
	if errors.As(err, &revert) {
		switch {
		case strings.Contains(revert.Reason, "ERC20InsufficientAllowance"):
			return "Check token allowance for the spender."
		case strings.Contains(revert.Reason, "ERC20InsufficientBalance"):
			return "Check the sender's token balance."
		}

		return "Inspect the decoded contract error before retrying."
	}

	var code ErrorCode
	if errors.As(err, &code) {
		hint, _ := code.Guidance()
		return hint.Hint
	}

	return ""
}

// IsRetryable reports whether a transient RPC failure may succeed on retry.
func IsRetryable(err error) bool {
	return !errors.Is(err, ErrBroadcastUnknown) && (errors.Is(err, ErrUnavailable) || errors.Is(err, ErrRateLimited))
}

// Uncertain reports that transaction submission or persistence needs reconciliation.
func Uncertain(err error) bool {
	return errors.Is(err, ErrBroadcastUnknown) || errors.Is(err, ErrCommitUnknown)
}

// Retryable reports transient failures suitable for backoff. For writes, retry
// with the same key and reconcile any recoverable attempt first.
func Retryable(err error) bool {
	return !Uncertain(err) && !errors.Is(err, ErrBroadcastAcknowledged) &&
		!errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) && IsRetryable(err)
}

// UserFault reports validation, configuration or other caller-correctable errors.
// Other failures can require examining the underlying error or chain state.
func UserFault(err error) bool {
	if Uncertain(err) || Retryable(err) {
		return false
	}

	var config *ConfigError
	if errors.As(err, &config) {
		return true
	}

	for _, code := range []ErrorCode{
		ErrMissingKey, ErrMissingTransaction, ErrSignerMismatch,
		ErrInvalidSimulation, ErrInvalidWaitOptions, ErrInvalidFees,
		ErrMissingBytecode, ErrInvalidValue, ErrInvalidPrivateKey,
		ErrMissingGasLimit, ErrInvalidBlock, ErrNoSigner, ErrInvalidTypedTx,
		ErrMissingAuthorizations, ErrInvalidAuthorization, ErrInvalidBlobSidecar,
		ErrInvalidAddress, ErrMissingRecipient, ErrWrongChain, ErrReadOnly,
		ErrInsufficientFunds, ErrKeyReused, ErrMaxFeeExceeded,
	} {
		if errors.Is(err, code) {
			return true
		}
	}

	return false
}

// SubmissionError retains a signed attempt when submission or waiting fails.
// Use errors.As to recover the handle even if the caller discarded the first result.
type SubmissionError struct {
	Attempt *Pending
	Cause   error
}

// Error reports the signed transaction identity and failure.
func (e *SubmissionError) Error() string {
	if e.Attempt == nil || e.Attempt.tx == nil {
		return fmt.Sprint(e.Cause)
	}

	return fmt.Sprintf("transaction %s: %v", e.Attempt.tx.Hash(), e.Cause)
}

// Unwrap preserves errors.Is and errors.As for the original failure.
func (e *SubmissionError) Unwrap() error {
	return e.Cause
}

// TransactionError identifies a signed attempt when SendAndWait returns an
// error. Cause preserves the submission or receipt error.
type TransactionError struct {
	Hash  common.Hash
	Nonce uint64
	Cause error
}

func (e *TransactionError) Error() string {
	if submission, ok := e.Cause.(*SubmissionError); ok {
		return submission.Error()
	}

	return fmt.Sprintf("transaction %s: %v", e.Hash, e.Cause)
}

func (e *TransactionError) Unwrap() error {
	return e.Cause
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
	TxHash    common.Hash
	Cause     error
}

// Error returns a readable reason when the node supplied revert data.
func (e *RevertError) Error() string {
	if e.Reason == "" {
		if len(e.Data) >= 4 {
			return fmt.Sprintf("evmkit: execution reverted (selector 0x%x)", e.Selector)
		}

		return "evmkit: execution reverted"
	}

	return "evmkit: execution reverted: " + e.Reason
}

// Unwrap exposes both ErrReverted and an available typed custom error.
func (e *RevertError) Unwrap() []error {
	causes := []error{ErrReverted}
	if e.Custom != nil {
		causes = append(causes, e.Custom)
	}

	if e.Cause != nil {
		causes = append(causes, e.Cause)
	}

	return causes
}

// Common errors from OpenZeppelin contracts, Uniswap V3, and Permit2.
var commonReverts = func() map[[4]byte]abi.Error {
	signatures := []string{
		"AccessControlUnauthorizedAccount(address,bytes32)",
		"AccessControlBadConfirmation()",
		"AddressEmptyCode(address)",
		"EnforcedPause()",
		"ExpectedPause()",
		"OwnableUnauthorizedAccount(address)",
		"OwnableInvalidOwner(address)",
		"ERC20InsufficientBalance(address,uint256,uint256)",
		"ERC20InsufficientAllowance(address,uint256,uint256)",
		"ERC20InvalidSender(address)",
		"ERC20InvalidReceiver(address)",
		"ERC20InvalidApprover(address)",
		"ERC20InvalidSpender(address)",
		"ERC721NonexistentToken(uint256)",
		"ERC721InsufficientApproval(address,uint256)",
		"ERC1155InsufficientBalance(address,uint256,uint256,uint256)",
		"SafeERC20FailedOperation(address)",
		"ReentrancyGuardReentrantCall()",
		"InvalidInitialization()",
		"NotInitializing()",
		"TransactionTooOld()",
		"V3TooLittleReceived()",
		"V3TooMuchRequested()",
		"V2TooLittleReceived()",
		"V2TooMuchRequested()",
		"ExecutionFailed(uint256,bytes)",
		"TooLittleReceived()",
		"TooMuchRequested()",
		"InvalidPath()",
		"AllowanceExpired(uint256)",
		"InsufficientAllowance(uint256)",
		"SignatureExpired(uint256)",
		"InvalidNonce()",
		"InvalidSigner()",
		"InvalidSignature()",
		"InvalidSignatureLength()",
		"InvalidContractSignature()",
		"InvalidAmount(uint256)",
		"LengthMismatch()",
	}

	bySelector := make(map[[4]byte]abi.Error, len(signatures))
	for _, signature := range signatures {
		decl, err := abi.ParseSelector(signature)
		if err != nil {
			panic(err)
		}

		inputs := make(abi.Arguments, len(decl.Inputs))
		for i, input := range decl.Inputs {
			kind, err := abi.NewType(input.Type, input.InternalType, input.Components)
			if err != nil {
				panic(err)
			}

			inputs[i].Type = kind
		}

		selector := [4]byte(crypto.Keccak256([]byte(signature))[:4])
		bySelector[selector] = abi.NewError(decl.Name, inputs)
	}

	return bySelector
}()

func safeRevertReason(reason string) string {
	switch reason {
	case "GS013":
		return "GS013: Safe transaction execution failed"
	case "GS020":
		return "GS020: Safe signatures are too short"
	case "GS026":
		return "GS026: Safe signature is invalid or its owner is out of order"
	default:
		return reason
	}
}

func commonRevertReason(selector [4]byte, data []byte) string {
	spec, ok := commonReverts[selector]
	if !ok {
		return ""
	}

	args, err := spec.Inputs.Unpack(data)
	if err != nil {
		return spec.Sig
	}

	values := make([]string, len(args))
	for i, arg := range args {
		values[i] = fmt.Sprint(arg)
	}

	return spec.Name + "(" + strings.Join(values, ", ") + ")"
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
