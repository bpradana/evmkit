# Implementation status

evmkit is in pre-1.0 development. The first implementation includes the client and wallet, chain presets, dynamic contracts, common token operations, SQL and Redis journaling, WebSocket-assisted event streams, an in-process test chain, and CLI tools.

The current API uses `PendingBlock` for the pending block tag and `Pending` for transaction state. The kit returns a receipt wrapper that embeds the go-ethereum receipt and exposes `DryRun`. Chain presets are constructor functions, and `GasStrategyFor` provides a per-send override.

Open work from the specification includes complete multi-process nonce recovery, journal retention, replacement recovery beyond the recent block window, managed-provider-specific signer constructors, and full ENS normalization. The generator produces evmkit-native bindings by default and supports standard go-ethereum bindings with `--geth`. NatSpec extraction, richer generated filters, some analyzers, and conformance tools remain open.

The local suite covers 71.5% of statements in the root package and 86.3% in `contract`. The specification sets an 85% floor for each. Remaining milestones include a value-moving integration suite across testnets and performance measurements. Release CI publishes platform archives, SPDX SBOMs, and a signed checksum attestation.
