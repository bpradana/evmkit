# Changelog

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
