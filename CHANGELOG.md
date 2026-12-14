# Changelog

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
