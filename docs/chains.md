# Chain behavior and settlement

- [Mainnet presets](#mainnet-presets)
- [Testnet and local presets](#testnet-and-local-presets)
- [Choose a confirmation policy](#choose-a-confirmation-policy)
- [Check provider capabilities](#check-provider-capabilities)

A preset supplies the chain ID, default endpoints, a block-time estimate, and a default confirmation count. The block time below is evmkit’s preset value. Actual production can be faster, slower, or irregular. Confirmations include the block containing the transaction, so two confirmations means inclusion plus one subsequent block. [Chain presets](../chains/chains.go)

## Mainnet presets

The suggested depths are starting points for **reversible application updates**. For withdrawals, irreversible credits, or other high-value actions, use the appropriate finalized state or L1 settlement condition. Finality timings are approximate under normal network conditions.

| Chain (ID) | Preset block time | Default confirmations | Suggested reversible depth | Time to finality and RPC caveats |
| --- | ---: | ---: | --- | --- |
| Ethereum (1) | 12 s | 2 | 2–3 | Typically 13–19 min. Use `finalized` for protocol finality. Old state and debug traces may require a separate endpoint. [Proof-of-stake consensus](https://ethereum.org/developers/docs/consensus-mechanisms/pos/) |
| Base (8453) | 2 s | 1 | 2–3 L2 blocks | About 20 min to L1 batch finality. Flashblock preconfirmations arrive earlier. Check which pending view the provider serves and budget for the L1 data fee. [Base transaction finality](https://docs.base.org/specifications/transactions/transaction-finality) |
| Arbitrum One (42161) | 250 ms | 1 | 2–3 L2 blocks | Variable time to post the batch, then Ethereum finality (typically another 13–19 min). Gas estimates include an L1 posting component. L2 confirmation depth and withdrawal eligibility measure different stages. [Arbitrum sequencer](https://docs.arbitrum.io/how-arbitrum-works/deep-dives/sequencer) · [Nitro protocol](https://docs.arbitrum.io/how-arbitrum-works/inside-arbitrum-nitro) |
| OP Mainnet (10) | 2 s | 1 | 2–3 L2 blocks | Usually 15–30 min from submission to finalized L2 state. Verify that the provider exposes meaningful `safe` and `finalized` heads. Account for the L1 data fee separately from execution gas. [OP Stack transaction finality](https://docs.optimism.io/op-stack/transactions/transaction-finality) |
| Scroll (534352) | 3 s | 1 | 2–3 L2 blocks | Variable. Batch commitment and proof finalization happen on L1, followed by Ethereum finality for the proof transaction. Confirm access to the L1 fee oracle and verify the provider’s finalized head. [Scroll rollup lifecycle](https://docs.scroll.io/en/technology/chain/rollup/) · [Scroll transaction fees](https://docs.scroll.io/en/developers/transaction-fees-on-scroll/) |
| Polygon PoS (137) | 2 s | 1 | 2–3, or wait for a milestone | Milestones typically finalize in 2–5 s under Heimdall v2. Use `finalized` to track that milestone-backed head. Ethereum checkpoints follow their own schedule for bridge operations. [Polygon PoS finality](https://docs.polygon.technology/pos/concepts/finality/finality) |
| BNB Smart Chain (56) | 1 s | 1 | 3, or wait for `finalized` | Fast finality normally takes a few blocks. Elapsed time depends on block cadence and validator votes. BSC also describes a slower fallback, so check the finalized head for settlement. [BSC finality RPC](https://docs.bnbchain.org/bnb-smart-chain/developers/json_rpc/bsc-api-list/) |
| Avalanche C-Chain (43114) | 1 s | 1 | 1 accepted block | About 1 s under normal Snowman consensus operation. Use the C-Chain EVM endpoint and verify that the provider’s receipt and head reflect accepted blocks. [Avalanche consensus](https://build.avax.network/docs/primary-network/avalanche-consensus) · [C-Chain RPC](https://build.avax.network/docs/rpcs/c-chain) |
| Linea (59144) | 2 s | 1 | 2–3 L2 blocks | Linea documents a median of about 2 h to hard finality, including proof verification and L1 finality. Its documented soft inclusion is around 1 s. Use the provider’s hard-finalized head for settlement. [Linea transaction finality](https://docs.linea.build/network/overview/transaction-finality) |
| ZKsync Era (324) | 1 s | 1 | 2–3 L2 blocks | Variable. Track L1 batch commitment, proof, and execution, then confirm the L1 execution transaction’s finality when needed. Use the preset’s Era-specific Multicall3 address and ZKsync tooling for chain-specific transaction formats. [ZKsync transaction lifecycle](https://docs.zksync.io/zksync-protocol/era-vm/transactions/transaction-lifecycle) · [ZKsync RPC](https://docs.zksync.io/zksync-protocol/api/zks-rpc) |

## Testnet and local presets

Use these depths to exercise application behavior. For integration tests that specifically exercise finality, wait for the relevant network stage and set a deadline long enough for testnet delays.

| Chain (ID) | Preset block time | Default confirmations | Suggested test depth | Time to finality and RPC caveats |
| --- | ---: | ---: | --- | --- |
| Ethereum Sepolia (11155111) | 12 s | 1 | 1–2 | Uses Ethereum epochs, so allow tens of minutes and extra time if finality stalls. Confirm that the endpoint serves Sepolia. [Ethereum testnets](https://ethereum.org/developers/docs/networks/) |
| Ethereum Hoodi (560048) | 12 s | 1 | 1–2 | Same slot and epoch timing, with testnet-specific validator conditions. Hoodi is designed for validator and protocol testing. The evmkit preset has no Multicall3 address. [Ethereum testnets](https://ethereum.org/developers/docs/networks/) |
| Base Sepolia (84532) | 2 s | 1 | 1–2 L2 blocks | Variable batch posting plus Sepolia finality. Verify the testnet endpoint and finalized head when testing settlement. [Base transaction finality](https://docs.base.org/specifications/transactions/transaction-finality) |
| Arbitrum Sepolia (421614) | 250 ms | 1 | 1–2 L2 blocks | Variable batch posting plus Sepolia finality. Confirm that the RPC reports the Arbitrum Sepolia ID and serves the required historical state. [Arbitrum sequencer](https://docs.arbitrum.io/how-arbitrum-works/deep-dives/sequencer) |
| OP Sepolia (11155420) | 2 s | 1 | 1–2 L2 blocks | Variable batch posting plus Sepolia finality. Verify `safe` and `finalized` against the endpoint used in tests. [OP Stack transaction finality](https://docs.optimism.io/op-stack/transactions/transaction-finality) |
| Anvil (31337) | 1 s | 1 | 1 mined block | Controlled by the local node’s mining mode. Mine explicitly in deterministic tests and pin the fork block when importing upstream state. [Anvil reference](https://getfoundry.sh/reference/anvil/anvil) |

## Choose a confirmation policy

1. Use `evmkit.WithConfirmations(n)` to set the client default. Override one wait with `evmkit.Confirmations(n)` when an operation needs a different depth.
2. Use `evmkit.UntilFinalized()` when the provider exposes the finalized head your application needs. This wait checks canonical inclusion and compares the receipt height with the finalized head.
3. For bridge withdrawals or proof-dependent actions, check the bridge or rollup contract’s eligibility condition. A finalized L2 receipt can precede that condition.
4. Give settlement its own context deadline. If waiting times out, retain the original operation ID and signed hash so the application can resume tracking.

## Check provider capabilities

Run `evmkit doctor RPC_URL` against each configured endpoint. It tests pending blocks, historical state for a sample height, and `debug_traceCall`. Probe the exact block range and methods your application uses. [CLI guide](cli.md)

For finality-sensitive operations, compare the results of `eth_getBlockByNumber` with `latest`, `safe`, and `finalized` while the chain is progressing. Verify the tags’ documented meanings for that network. An unsupported or stale tag needs a different verified endpoint or a settlement check against the relevant on-chain contract.

Check `eth_getLogs` page limits for event backfills and test `eth_subscribe` on the WebSocket endpoint. Probe state overrides, `eth_simulateV1`, and `debug_traceTransaction` individually if your application calls them.

**Next** · [Production checklist](production.md)
