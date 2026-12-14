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

**Next** · [Documentation index](README.md)
