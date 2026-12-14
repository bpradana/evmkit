# Glossary

| Term | Meaning |
| --- | --- |
| ABI | Names and Solidity types used to encode contract calls and decode results, logs, and errors. |
| Nonce | The sender’s transaction sequence number. Two transactions from one sender at the same nonce compete for inclusion. |
| Idempotency key | An application operation ID used to recover the same journaled payment on retry. |
| Replacement | A new transaction using the same sender and nonce. A speed-up raises fees for the same call. A cancellation uses a different payload. |
| Reorg | A change in the canonical chain that can remove a previously included transaction or event. |
| Confirmation | Inclusion of the transaction or a block built on its inclusion block. |
| Finality | The chain’s protocol-level assurance that an included block will remain canonical. |
| Journal | Durable or in-memory storage for signed transaction bytes and their lifecycle state. |
| Receipt | The on-chain result of executing a transaction, including status, gas used, and logs. |
| Base unit | The smallest integer unit recorded on-chain. For ETH the base unit is wei. |

| Authority | EOA whose signature authorizes an EIP-7702 delegation. A relayer can pay for the transaction. |
| Delegate | Contract whose code executes in the authority's account context after EIP-7702 authorization. |
| Bundler | Service that accepts ERC-4337 user operations and submits them through EntryPoint. |
| EntryPoint | Contract that verifies and executes ERC-4337 user operations. Its version determines hashing rules. |
| Paymaster | ERC-4337 contract that pays for an operation under its own policy. |
| Permit | Off-chain signature that grants a spending allowance when submitted to the appropriate contract. |
| Fee cap | Maximum cost per unit of execution gas that the signer authorizes. |
| Priority fee | Portion of the execution fee offered to the block producer above the base fee. |
| Blob gas | Separate fee market for EIP-4844 blob data. A blob transaction has a separate blob fee cap. |
| Sidecar | Blobs, commitments, and proofs sent alongside the signed blob transaction. |
| Checkpoint | A block and log position used to resume event processing. Its block hash detects a changed history. |

An application **operation ID** identifies an intent such as a payout. A **transaction hash** identifies one signed attempt. A speed-up changes the transaction hash while retaining the operation ID and account nonce. A **user-operation hash** identifies a bundler operation and differs from the containing transaction hash.

**Next** · [Documentation index](README.md)
