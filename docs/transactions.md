# Transactions and recovery

A wallet combines a client and a signer. A call to `Wallet.Send` prepares, signs, journals, and broadcasts synchronously. It returns `(*Pending, error)` before inclusion. A non-nil handle alongside an error can identify a prepared attempt or an uncertain broadcast. [Recover a transaction](recovery.md)

## Select a signer and mode

Use a dedicated funded testnet account for initial live sends. Configure the expected chain through `WithChain`, then attach a signer with `client.WithSigner(signer)`. Load a private key with `PrivateKeyFromEnv`, or use the `signer` package for an encrypted keystore, mnemonic, or remote secp256k1 signing service. `PrivateKeyFromEnv` unsets the variable in the current process after reading it.

Use `WithDryRun` to exercise wallet preparation with an active signer. It simulates and signs without broadcasting, and a successful wait returns a synthetic receipt with `DryRun == true`. Use `WithReadOnly` for a process that only needs to read chain data. [Dry-run example](examples/dryrun/preview_test.go)

## Supply the amount, fees, and payment ID

A native send requires a recipient and an amount in smallest units. Use `units.Parse(text, 18)` for validated user input on ETH-denominated networks. Use `EstimateCost` to preview execution costs and applicable L1 fees on supported rollups. A cost estimate can change as network conditions change.

The client’s gas policy sets a fee when the transaction omits it. Configure a ceiling with `WithMaxFee` in wei per gas unit. Replacement fees also respect the client’s ceiling. Simulation can help catch reverts before broadcast. A successful simulation can still be followed by a revert if state changes before inclusion.

`evmkit.Key(paymentID)` associates a payment with a journal identity. The journal checks the submitted intent, including recipient, amount, calldata, access list, blob references, and authorizations where applicable. Changing the intent under the same key returns `ErrKeyReused`. Store the key durably and reuse it across attempts for that same business action. Configure a [durable store](storage.md) for retries across process restarts.

### Choose a fee strategy

Pass `WithGasStrategy` to set a client policy or `GasStrategyFor` to select
a policy for an individual transaction. Each strategy returns execution fee
fields through `evmkit.GasStrategy`.

| Strategy | Behavior |
| --- | --- |
| `gas.Auto()` | Uses the default EIP-1559 or legacy calculation. |
| `gas.Fixed(price)` | Sets a constant legacy gas price in wei. |
| `gas.Capped(maxFee, inner...)` | Rejects fees above the cap with `ErrMaxFeeExceeded`. It wraps automatic fees when an inner strategy is omitted. |
| `gas.Percentile(p)` | Uses fee history rewards at percentile `p` on EIP-1559 chains. Valid percentiles range from 0 to 100. |

Use `WithMaxFee` for a client-wide ceiling that also applies to replacement
attempts. [Fee strategy API](https://pkg.go.dev/github.com/bpradana/evmkit/gas)

## Use multiple signers or workers

`NewWalletPool` uses round-robin routing for unkeyed sends. For a keyed send, it checks every configured signer's journal for the original payment before choosing an account for a new key. Reordering or adding signers preserves retries as long as the original signer is still in the pool and the original journal is available. **Removing a signer while its payment keys can still be retried can send a duplicate payment.** Route those retries explicitly using the original signer and journal, or preserve the application’s key-to-signer assignment.

Keyed sends through pools on the same client are coordinated in-process. If separate clients or workers can submit the same payment concurrently, serialize by payment key in the application or persist the assigned sender before sending.

The default store coordinates each account within one client. Clients in one process can share a single memory store. Processes that share a signer need a shared PostgreSQL or MySQL store and a coordinated recovery plan. [Transaction storage](storage.md)

## React to the observed result

| Result | Application response |
| --- | --- |
| Submission succeeds | Record the hash and wait with a separate context appropriate for settlement |
| `ErrBroadcastUnknown` | Preserve the payment ID and any signed hash. Continue waiting or load the stored payment with `Wallet.Pending` |
| `ErrNonceTooLow` | Reconcile the sender’s nonce, existing receipt, and journal before attempting another payment |
| `ErrKeyReused` | Stop and compare the stored payload with the business record |
| Receipt with status zero | Record the mined failure and use `errors.As` to inspect `*RevertError` |
| `ErrReplaced` | Inspect the receipt if available and reconcile the payment before retrying |

`ErrBroadcastUnknown` can occur before the client gets a response or when waiting ends without a settled result. The transaction may still land. `Wait` can rebroadcast the stored signed bytes when the node loses the transaction. A fresh payment key would represent a different logical payment. [Error reference](errors.md) · [Runnable lost-response example](examples/payments/payment_test.go)

## Wait for settlement

The client’s confirmation count defaults to its chain preset, or one for a custom chain. One confirmation includes the block containing the transaction. Override it for one wait with `evmkit.Confirmations(n)`. Use `evmkit.UntilFinalized()` for stronger settlement on networks with a finalized block tag. Set an overall wait deadline independently of the per-RPC timeout.

If the account nonce has been consumed at the requested confirmation level and none of the journaled attempts has a receipt, `Wait` returns `ErrReplaced`. The receipt can be nil if the winning transaction is outside the recent search window or its receipt is unavailable.

A successful network receipt establishes inclusion at the requested confirmation level. Persist any stronger business requirements separately, such as the events your contract should produce.

## Replace or cancel a pending transaction

`SpeedUp` signs a higher-fee attempt at the same nonce. It raises the old fee and takes the current base fee or suggested legacy gas price into account. It refuses to sign when the journal records a competing payment at that nonce. `AutoSpeedUp` accepts an interval and caller-supplied fee cap. `Cancel` submits a higher-fee zero-value self-transfer at that nonce. Both attempts can coexist at providers until one is included. The original can still win the race.

Call `Resolve` on the original pending handle to wait for finality and determine the journaled outcome. It reports `Executed` or `Cancelled` when it can establish that outcome. A returned error or an externally replaced transaction may require additional reconciliation. [Journal inspection](cli.md#inspect-or-repair-a-transaction-store)

For EIP-7702, a speed-up keeps the original authorization list, and a cancellation uses an EIP-1559 self-transfer. `Delegate(address)` signs a self-sponsored authorization after the wallet reserves the outer nonce. Keyed retries reuse the operation even if the authority nonce has advanced.

For EIP-4844, both replacement operations reuse the original sidecar and at least double the execution fee cap, priority fee cap, and blob fee cap. Each applicable fee ceiling still applies. A blob cancellation pays for the sidecar if mined, so compare that cost to waiting for the original attempt.

## Separate preparation from broadcast

`Prepare` signs and reserves a nonce. Retain the signed bytes when you manage submission yourself. `SendRaw` accepts the prepared transaction and recognizes signed attempts with existing receipts. Use an application outbox to record business state and the intent to submit a transaction together. [Application outbox](storage.md#application-outbox)

## Transaction lifecycle

```mermaid
flowchart LR
    A[Validate and simulate] --> B[Estimate gas and fees]
    B --> C[Reserve sender nonce]
    C --> D[Sign and save to journal]
    D --> E[Broadcast signed bytes]
    E --> F[Track receipt and confirmations]
    F --> G[Record settled outcome]
    F -->|Still pending| H[Speed up or cancel]
    H --> E
```

Validation and simulation failures occur before a new signed transaction is journaled. An accepted broadcast returns a signed hash. If the result is uncertain, recover the journaled attempt before changing the fee, nonce, or payment ID.

For one-call settlement, use `Wallet.SendAndWait` with the client’s confirmation defaults. When submission and settlement use separate deadlines, retain the pending handle and call `Wait` with the settlement context. Review the [chain guide](chains.md) for fee and finality differences.

**Next** · [Events](events.md)
