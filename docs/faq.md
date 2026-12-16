# Frequently asked questions

**Do I need a key to read a contract?** No. Create a read-only client and bind an ABI to the contract address.

**Why does the wallet save signed bytes?** A node can accept a write and lose the response. The journal keeps the same hash and nonce available for recovery after a timeout or restart.

**Can two workers share one sender?** Yes. Use the same [PostgreSQL or MySQL store](storage.md) across processes. Store a stable operation ID for each payment.

**Can I generate bindings for a proxy?** Generate using the ABI of its current implementation and bind the Go reader or writer to the proxy address.

**Where are stuck transactions and provider failures covered?** See [Troubleshooting](troubleshooting.md).

## What should I store for each payment?

Store its stable ID, chain ID, sender, recipient, asset address, and base-unit amount. Keep the journal durable and record the observed transaction hash when available. Store the receipt block hash when your application needs to reverse an effect after a reorg.

## Can I retry after a timeout?

Keep the original payment ID and load the journal entry with `Wallet.Pending`. The node may already have accepted the signed transaction. A new payment ID can create a separate send.

## Why do my token amounts have six or eighteen decimal places?

ERC-20 contracts define their precision. Parse text through the token reader and use `TransferAmount` when you want to check the token address and precision before signing. [Typed amount recipe](cookbook.md#send-usdc-with-a-payment-id)

## When does a cancelled transaction stop being a risk?

The original and the cancellation compete for the same nonce. Use `Resolve` to wait for the finalized winner before recording that the payment was cancelled. A cancellation can still consume gas and, for blob transactions, blob fees.

## Why does a successful transaction still need confirmation tracking?

An included receipt can disappear in a reorg. Choose confidence based on the chain and the value of the downstream action. Use finalized settlement where the provider and network support it. [Chain behavior](chains.md)

**Next** · [Glossary](glossary.md)
