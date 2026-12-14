# Frequently asked questions

**Do I need a key to read a contract?** No. Create a read-only client and bind an ABI to the contract address.

**Why does the wallet save signed bytes?** A node can accept a write and lose the response. The journal keeps the same hash and nonce available for recovery after a timeout or restart.

**Can two workers share one sender?** Yes. Use a shared nonce manager and a durable journal. Store a stable operation ID for each payment.

**Can I generate bindings for a proxy?** Generate using the ABI of its current implementation and bind the Go reader or writer to the proxy address.

**Where are stuck transactions and provider failures covered?** See [Troubleshooting](troubleshooting.md).

**Next** · [Glossary](glossary.md)
