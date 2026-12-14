# How evmkit fits together

The **Client** owns the chain configuration and RPC connections. Use it for calls, balances, blocks, and event streams. Close it after the work that uses those connections has finished.

A **Wallet** combines the client with a signer. It prepares transactions, estimates their maximum cost, and reserves a nonce. Each EVM sender has a single sequence of nonces. The default allocator coordinates sends within the same client process. Multiple processes using a sender need a shared [nonce manager](operations.md).

The **journal** stores signed transaction bytes before broadcast. An RPC can accept a transaction and lose the response, so receipt tracking cannot depend on whether the original request returned success. The saved bytes produce the same hash when broadcast again. Add a stable `evmkit.Key(paymentID)` so a restarted worker can recover the same payment. Persist the key in the same database record as the application’s intent.

A **Pending** holds the signed hash and any submission error. Its `Wait` method looks for an included receipt, checks confirmations, and tracks journaled replacements of the same nonce. A confirmed receipt is where an application can mark the operation complete. A dry run or no-op can produce a synthetic result, so check its flags before reading block information.

**Next** · [Transactions](transactions.md)
