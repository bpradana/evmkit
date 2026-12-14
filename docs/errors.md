# Error reference

Use `errors.Is` for classifications and `errors.As` to inspect typed errors. `IsRetryable` identifies transient RPC errors for operations that are safe to repeat.

| Classification | What to check |
| --- | --- |
| `ErrInvalidAddress` | Check the hex string and its EIP-55 checksum. For ENS on an L2, configure a mainnet resolver. |
| `ErrMissingRecipient` | Set a recipient or use `Wallet.Deploy`. |
| `ErrWrongChain` | Compare the RPC chain ID with the configured preset. |
| `ErrReadOnly` | Check the client mode and requested operation. |
| `ErrInsufficientFunds` | Check value plus gas and any additional L1 fee. |
| `ErrKeyReused` | Check the payment ID and stored payload. |
| `ErrNonceTooLow` | Reconcile the sender's nonce with the journal and receipt. |
| `ErrUnderpriced` | Check the node's fee minimum and replacement increase. |
| `ErrMaxFeeExceeded` | Check the configured fee ceiling. |
| `ErrReverted` | Inspect `RevertError.Reason`, `Simulated`, and any custom arguments. |
| `ErrReplaced` | Inspect the replacement receipt when available. A nil receipt means the winner could not be identified. |
| `ErrAlreadyMined` | Read the existing receipt. |
| `ErrBroadcastUnknown` | Preserve the payment ID and signed hash while reconciling the outcome. |
| `ErrJournal` | Restore journal access and recover the signed bytes before continuing. |
| `ErrRateLimited` | Check provider quotas and endpoint limits. |
| `ErrUnavailable` | Check provider connectivity and timeouts. |
| `ErrNotFound` | Check the hash and network, or wait for inclusion. |
| `ErrClosed` | Create a client with an open lifecycle. |

`*RPCError` exposes provider code, method, raw data, and a redacted endpoint. Its formatted error omits provider message and data, which may include sensitive content. `*ConfigError` lists invalid settings. `*DecodeError` identifies a mismatch between ABI output and the Go destination.
