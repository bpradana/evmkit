# Chain behavior

A preset supplies a chain ID, RPC defaults, and selected deployment addresses. An RPC endpoint may disable methods even when the chain supports them. Run `evmkit doctor` against each provider used by your application.

| Network family | Integration considerations |
| --- | --- |
| Ethereum | Choose confirmations according to the value at risk. Use the finalized block tag when protocol finality is required. |
| OP Stack | Execution gas and the L1 data fee are distinct. Budget for both and verify that the configured RPC exposes the gas price oracle calls. |
| Arbitrum | The node’s gas estimate accounts for an L1 component. The sequencer’s short block interval does not imply L1 finality. |
| Scroll | Budget for the L1 data fee in addition to execution gas. Confirm fee oracle access through the provider. |
| ZKsync Era | Use the chain-specific Multicall3 deployment. The standard wallet sends normal EVM transaction types. ZKsync-specific transaction formats require chain-specific tooling. |
| Local Anvil | Pin the fork block for reproducibility. Its local finality and timestamps are testing controls. |

`pending` state, state overrides, `eth_simulateV1`, and `debug_traceTransaction` depend on the RPC implementation and plan. Check behavior on the exact endpoint before relying on those methods in production.

**Next** · [Production checklist](production.md)
