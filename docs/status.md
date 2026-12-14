# Implementation status

evmkit is in pre-1.0 development. The first implementation includes the client and wallet, chain presets, dynamic contracts, common token operations, SQL and Redis journaling, WebSocket-assisted event streams, an in-process test chain, and CLI tools.

The current API uses `PendingBlock` for the pending block tag and `Pending` for transaction state. The kit returns a receipt wrapper that embeds the go-ethereum receipt and exposes `DryRun`. Chain presets are constructor functions, and `GasStrategyFor` provides a per-send override.

Open work from the specification includes complete multi-process nonce recovery, a journal retention policy, managed-provider-specific signer constructors, and full ENS normalization. The generator produces evmkit-native bindings by default and supports standard go-ethereum bindings with `--geth`. Native bindings include typed indexed event filters and method NatSpec from artifacts that supply it.

The workspace suite covers 78.5% of statements in the root package and 86.7% in `contract`, counting coverage from tests across modules. The 85% pre-1.0 target is still open for the root package. Remaining milestones include a value-moving integration suite across testnets and performance measurements. Release CI publishes platform archives, SPDX SBOMs, and a signed checksum attestation.

**Next** · [Documentation index](README.md)
