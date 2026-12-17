# Project tooling architecture

Project configuration loads local YAML and resolves secrets only for operations that need them. The registry stores network-scoped deployment records and verifies chain evidence using the core client. The explainer reads existing transactions and resolves optional ABIs through a caller-supplied function. No project package opens a connection on load.

```mermaid
flowchart LR
    CLI --> config
    CLI --> deployment
    CLI --> explain
    config --> YAML
    deployment --> client
    deployment --> explain
    explain --> client
    explain --> contract
    App[Application] --> config
    App --> deployment
    App --> indexer
```

Existing flag-driven generation, direct client construction and typed indexer registration remain available. Indexer sources resolved by the application still pass through the existing source fingerprint checks.

The main configuration and manifest formats have independent schema versions.
Source definitions and ABI bytes are selected before generation. Remote
discovery is an explicit CLI operation and emits the provider and hash.
The manifest writer serializes cooperating local writers, and RPC work
runs outside its file lock.

A normal explanation reads the signed transaction, receipt and canonical
header. Optional tracing uses that same RPC client and reconfirms the
canonical header before attaching the trace. Deployment verification uses
the explainer only when internal creation tracing is explicitly enabled.
The dependency is one-way, and the explainer can be used without any
deployment metadata.

Current limits include provider-specific tracing outside Geth-compatible
callTracer, automatically reconstructing upgrade histories, and ABI version
selection within a single upgrade transaction. Generation reads local ABI and artifact files.
