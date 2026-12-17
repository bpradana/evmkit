# Changelog

## v1.1.0

- Add error action helpers, recoverable submission errors, opt-in strict transaction keys, and a one-time live memory journal warning.
- Add PostgreSQL payment and indexer starters and an end-to-end payment tutorial. Expand doctor with safe and finalized block probes and read-only journal schema checks.
- Filter unresolved journal attempts and preview nonce-gap repair. Add directory watch mode for Foundry and Hardhat artifacts.
- Expose replacement, stuck nonce, and indexer lag metrics with a sample Grafana dashboard.
- Add test-chain helpers for lost replies, mining stalls, deterministic reorgs, and Arbitrum-style posting gas and OP-style L1 fee fixtures.

[Payments tutorial](https://github.com/bpradana/evmkit/blob/v1.1.0/docs/payments-15-minutes.md) · [CLI reference](https://github.com/bpradana/evmkit/blob/v1.1.0/docs/cli-reference.md)

## v1.0.1

- Estimate gas for cancellation and authorized nonce-gap fills, with a 21,000 minimum. The estimate can include rollup posting costs and execution by EIP-7702-delegated senders.
- Read pending and confirmed nonces outside the store transaction for raw submission, gap repair, and authorization reconciliation. The store still atomically allocates, signs, and persists managed attempts.
- Cover rollup-style gas estimates, delegated cancellation, and nonce lookup placement with regression tests.

## v1.0.0

- Establish the v1 compatibility policy for documented Go APIs and CLI behavior. The SDK and five optional modules retain their existing import paths and require Go 1.26 or later.
- Expand the onboarding, production, migration, and recovery guides. Add a worked comparison of transaction submission with EVMKit and go-ethereum.
- Add READMEs for each optional module and a generated reference for CLI commands and vet analyzers. CI checks that reference and compiles Go examples in the guides and module READMEs.
- Add focused tests for project configuration, deployment metadata, and transaction explanation.

[Compatibility policy](https://github.com/bpradana/evmkit/blob/v1.0.0/docs/status.md#v1-compatibility) · [Upgrade guide](https://github.com/bpradana/evmkit/blob/v1.0.0/docs/migration.md#upgrade-from-v070) · [CLI reference](https://github.com/bpradana/evmkit/blob/v1.0.0/docs/cli-reference.md)

## v0.7.0

- Load optional project YAML with fail-fast validation, lazy environment expansion, editor schema, and offline binding generation.
- Track versioned deployment manifests, resolve contract aliases, import Foundry broadcasts, and verify canonical creation, code and proxy evidence.
- Explain transactions and simulations from ABI and RPC evidence. The CLI supports structured JSON, optional call traces, and existing journal keys.

[Project toolkit guide](https://github.com/bpradana/evmkit/blob/v0.7.0/docs/project.md)

## v0.6.1

- Verify finalized backfill ranges through their parent hashes and one canonical tail check per range. Application writes and checkpoints continue to commit in one transaction per block.
- Record a 2.67 s median for the Ethereum mainnet USDC backfill, compared with 6.40 s for the instrumented v0.6.0 baseline and 5.27 s for Ponder 0.18.10. Every trial matched all 1,566 reference rows.

[Indexer guide](https://github.com/bpradana/evmkit/blob/v0.6.1/docs/indexer.md) · [Mainnet benchmark](https://github.com/bpradana/evmkit/blob/v0.6.1/docs/why-evmkit.md#ethereum-mainnet-indexer-benchmark)

## v0.6.0

- Embed a typed EVM event indexer with atomic checkpoints, live and historical synchronization, bounded optimistic rollback, discovery, and replay.
- Support PostgreSQL and MySQL with database/sql, Bun, and GORM. Add native pgx support for PostgreSQL.
- Add typed indexer bindings, read-only CLI diagnostics, and runnable projection examples.
- Move the pending balance lookup outside transaction-store locks while keeping nonce allocation and signed persistence atomic.
- Compare evmkit and Ponder using the same Ethereum mainnet USDC logs.

[Indexer guide](https://github.com/bpradana/evmkit/blob/v0.6.0/docs/indexer.md) · [Mainnet benchmark](https://github.com/bpradana/evmkit/blob/v0.6.0/docs/why-evmkit.md#ethereum-mainnet-indexer-benchmark)

## v0.5.0

- Support atomic transaction preparation and recovery on MySQL 8.4 with InnoDB. Existing MySQL journal entries survive migration.
- Use a single store configuration. Remove standalone nonce managers, Redis adapters, caller-owned SQL preparation transactions, `Wallet.Deploy`, and `Pending.Err`.
- Support MySQL alongside PostgreSQL in the journal CLI.

[Migration guide](https://github.com/bpradana/evmkit/blob/v0.5.0/docs/migration.md) · [Verification](https://github.com/bpradana/evmkit/blob/v0.5.0/docs/verification.md)

## v0.4.0

- Require Go 1.26 or newer and update dependencies to address the reported advisories.
- Return pending attempts and explicit errors from wallet, contract and token writes.
- Coordinate idempotency, nonce allocation and signed persistence in one atomic memory, PostgreSQL or SQLite store.
- Generate one concrete contract binding with wallet-backed writes, typed revert errors and event iterators.
- Rename token constructors to use a `New` prefix and make gas-consuming gap repair explicit.

[Migration guide](docs/migration.md) · [Verification](docs/verification.md)

## v0.3.1

- Support fee bumps and cancellation for EIP-7702 and EIP-4844. Blob replacements retain their sidecars and at least double all three fee fields.
- Add `Delegate` for self-sponsored authorizations signed after nonce allocation. Accept transaction options, including idempotency keys, in `SendTyped`.
- Bind decimal amounts to token addresses and chains. Add parsing, subtraction, comparison, zero checks, and typed ERC-20 transfers.
- Expand the cookbook and operational guides with inline examples and compile every Go snippet in the guides in CI.

## v0.3.0

- Submit EIP-7702 and EIP-4844 transactions through the wallet’s standard `Send` pipeline. Normalize remote authorization signatures and support `SendAndWait`.
- Return batch-bound typed multicall handles, batch token and vault reads, and infer the signing wallet in EIP-2612 and Permit2 permit helpers. See the [migration guide](docs/migration.md#typed-sends-and-batches).
- Add EntryPoint v0.7 and v0.8 hashing, v0.7 SimpleAccount signing, Permit2 presets, and single-option OpenTelemetry instrumentation.
- Fetch verified ABIs from Sourcify or Etherscan, resolve standard proxies, and generate bindings from deployed addresses. Add project scaffolding, the Foundry development loop, RPC commands, and decoded traces.
- Add decimal-aware amounts, retry and recovery guidance, and argument decoding for common contract reverts.
- Add RPC capture and replay, offline fork caches, gas snapshots, more Go examples, and guides for production operation and recovery.

## v0.2.0

- Support Go 1.25 and move the CLI, build-time vet tool, signer helpers, and Redis and SQL adapters into optional modules.
- Add block selectors to `Nonce` and `Code`, and add typed deployment options and an ABI method builder.
- Add chain presets, typed multicall, EIP-2612 and Permit2 signing, simulation overrides, and Anvil fixtures.
- Support prepared EIP-7702 and EIP-4844 writes and ERC-4337 EntryPoint v0.7 bundler methods.
- Add OpenTelemetry middleware and CLI commands for state reads and ABI operations. Generate bindings for artifact directories and include NatSpec and typed indexed filters.
- Split ERC-721 and ERC-1155 into separate source and test files.

## v0.1.2

- Preserve ABI input names in native Go method and constructor signatures. Generate stable fallback names for unnamed inputs and resolve Go naming conflicts.
- Generate offline ABI and selector tests in `bindings_test.go` for native and go-ethereum bindings. Check generated tests with `gen --check` and preserve existing handwritten tests.

## v0.1.1

- Reuse nonces from rolled-back SQL preparations and keep keyed pool retries on their journaled signer when membership changes.
- Detect older external replacements at the requested confirmation depth, and refuse to fee-bump a competing payment.
- Index journal entries by nonce and retain settled payment keys for retries.
- Return a synthetic receipt marked `NoOp` when no approval is needed.
- Handle provider head differences in quorum height reads, respect deadlines in the endpoint limiter, and verify unconfirmed log pages across reorgs.

## v0.1.0

- Add typed ERC-4626 vault, WETH9-compatible wrapped native, and ERC-6909 multi-token wrappers.
- Add EVM reads, wallet sends, provider routing, dry-run mode, and go-ethereum binding compatibility.
- Add runtime ABI helpers, token readers and writers, Multicall3, and log streams.
- Add SQL journals, fee and nonce policies, in-process test infrastructure, and command-line tooling.
- Add quick starts, migration guidance, error documentation, and contribution and security policies.
- Publish CLI archives for Linux, macOS, and Windows with SPDX SBOMs and an attested checksum manifest.
