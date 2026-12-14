# How evmkit fits together

- [Clients and wallets](#clients-and-wallets)
- [The send lifecycle](#the-send-lifecycle)
- [Pending states](#pending-states)
- [Idempotency and nonces](#idempotency-and-nonces)

## Clients and wallets

A **Client** owns chain configuration, RPC connections, and routing policy. Use it for balances, calls, blocks, and event streams. Bind an ABI to the client and contract address to encode calls and decode results. A generated binding uses the same client and wallet interfaces.

A **Wallet** attaches a signer to that client. It builds and signs transactions, reserves nonces, and submits signed bytes. Several wallets can share one client. Wallets backed by the same sender on the same client coordinate nonce allocation through a shared lock.

## The send lifecycle

```mermaid
flowchart TD
    A["Application records payment ID and intent"] --> B["Wallet prepares the transaction"]
    B --> C["Simulate and estimate gas and fees"]
    C --> D["Allocate nonce and sign"]
    D --> E["Journal signed bytes before broadcast"]
    E --> F{"Broadcast outcome"}
    F -->|Acknowledged| G["Track the signed hash"]
    F -->|Uncertain| H["Recover the same operation by key"]
    H --> G
    G --> I{"Receipt is canonical at the required depth?"}
    I -->|Pending or reorged| G
    I -->|Yes| J["Record the settled outcome"]
    G -->|Speed up or cancel| K["Journal a replacement at the same nonce"]
    K --> F
```

For self-sponsored EIP-7702, `Delegate` reserves the outer transaction nonce before signing the authorization and simulating the typed call. That authorization refers to the account nonce immediately after the outer transaction increments it.

The **journal** stores the signed bytes before transmission. Broadcasting the saved bytes again produces the same hash and cannot create a second on-chain execution. The journal also links replacements to the signed attempt they supersede. A durable journal carries those links across process restarts.

## Pending states

`Pending` is a handle for an attempted operation. `Err` and `Hash` report the immediate submission result. `Wait` observes the operation over time, including journaled replacements. Application state should reflect the evidence available at each step.

| Observation | Meaning | Application state |
| --- | --- | --- |
| Validation or simulation failed, with a zero hash | A signed attempt is unavailable | Record the rejection and fix the inputs |
| `Hash` succeeds | The wallet has signed bytes and the node acknowledged the send | Save the hash and track the operation |
| `ErrBroadcastUnknown` with a hash | A signed attempt may have reached the node | Recover by key or keep waiting on the signed hash |
| A receipt exists with fewer confirmations than requested | Inclusion is provisional | Keep tracking and allow for a reorg |
| `Wait` returns a successful receipt | The operation is included at the requested depth | Mark the operation complete under your settlement policy |
| `Wait` returns a failed receipt with `ErrReverted` | Execution reverted after inclusion, so gas was spent | Record the mined failure |
| `ErrReplaced` | Another transaction consumed the nonce, including a cancellation | Check the receipt or use `Resolve` to reconcile the winner |
| `DryRun` or `NoOp` receipt | The result is synthetic | Inspect the flags before reading block fields |

## Idempotency and nonces

A nonce is the sender's on-chain sequence number. An idempotency key is the application's stable identifier for one business operation. A fee bump keeps the original nonce. A retry with the same key reloads the stored operation, while a fresh key represents a separate intent.

Store the payment ID with the payee, chain, asset, and amount before attempting a write. Reuse the same values on retry. A conflicting payload returns `ErrKeyReused`. Assign one shared [nonce manager](operations.md) and durable [journal](journals.md) when multiple processes send from the same account. Keep the original signer available when retrying payments routed through a wallet pool.

**Next** · [Transactions](transactions.md)
