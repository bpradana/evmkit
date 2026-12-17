# Documentation

Start with [one read request](getting-started.md) or run one of the [examples](examples/README.md). The read examples run from their published Go package paths. The test examples run from a Go module that depends on evmkit.

| Guide | What it covers |
| --- | --- |
| [Getting started](getting-started.md) | Choosing a chain, reading balances at a block, amount conversion, and ENS |
| [Configuration](configuration.md) | Constructors, precedence, environment variables, RPC routing, and runtime modes |
| [Project toolkit](project.md) | Declarative configuration, deployment manifests, Foundry imports, and transaction explanation |
| [Transactions](transactions.md) | Signing, fee caps, simulation, idempotency, finality, replacements, and recovery |
| [Transaction storage](storage.md) | Memory, PostgreSQL, MySQL, SQLite, and migration |
| [Signers](signers.md) | Local keys, keyfiles, remote signers, and message signatures |
| [Contracts and tokens](contracts.md) | ERC-20, ERC-721, ERC-1155, ERC-6909, wrapped native tokens, ERC-4626 vaults, and ABI calls |
| [Embedded indexer](indexer.md) | Typed handlers, SQL transactions, discovery and replay |
| [Events](events.md) | Filters, inclusive backfills, streaming, cursors, and reorganizations |
| [Operations](operations.md) | Provider and signer setup, diagnostics, and incident recovery |
| [Testing](testing.md) | In-process EVM tests, RPC fault injection, scripted responses, and adapter integration |
| [CLI](cli.md) | Diagnosing an RPC, generating bindings, inspecting transactions, and repairing SQL transaction stores |
| [Error reference](errors.md) | Classifying failures and deciding when to retry |
| [Migration](migration.md) | Moving from ethclient and abigen while reusing existing types |
| [Cookbook](cookbook.md) | Short recipes that link to the full guides |
| [Implementation status](status.md) | Known limits and release gates |

The generated [Go API reference](https://pkg.go.dev/github.com/bpradana/evmkit) contains exported types, signatures, and package comments.

- [Advanced transactions and local testing](advanced.md) covers state overrides, Anvil forks, typed transactions, user operations, and OpenTelemetry.

## Learn and troubleshoot

- [Concepts](concepts.md)
- [Compare ethclient, abigen, and evmkit](why-evmkit.md)
- [Production checklist](production.md)
- [Chain behavior](chains.md)
- [Troubleshooting](troubleshooting.md)
- [FAQ](faq.md)
- [Glossary](glossary.md)
- [Account abstraction and signed permissions](account-abstraction.md)

- [Transaction storage](storage.md)
- [Recovery and inspection](recovery.md)
- [Architecture and migration inventory](architecture.md)
- [Observability](observability.md)

- [Verification and benchmark results](verification.md)
