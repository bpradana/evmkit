# Documentation

Start with the [read-only quick start](../README.md#quick-start) or run the [local payment test](../README.md#send-a-payment-locally). Both use Go 1.26 or newer. The [examples](examples/README.md) include published packages and tests you can run from your own module.

## Build an integration

| Task | Guides |
| --- | --- |
| Create a client and read a consistent view of chain state | [Getting started](getting-started.md) · [Configuration](configuration.md) · [Concepts](concepts.md) |
| Generate bindings and call contracts | [Contracts and tokens](contracts.md) · [CLI](cli.md) |
| Configure a project, resolve deployments, or explain a transaction | [Project toolkit](project.md) |
| Configure signing and send a transaction | [Signers](signers.md) · [Transactions](transactions.md) · [Storage](storage.md) |
| Consume logs or maintain a SQL projection | [Events](events.md) · [Indexer](indexer.md) |
| Test with a local chain or exercise provider failures | [Testing](testing.md) · [Runnable examples](examples/README.md) |

## Operate and upgrade

- [Production checklist](production.md) covers pre-deployment checks for senders and indexers.
- [Operations](operations.md) covers incident triage. Use the [recovery guide](recovery.md) to reconcile interrupted sends and the [observability guide](observability.md) to monitor them.
- [Chain behavior](chains.md) explains confirmation policies and provider capabilities.
- [Migration](migration.md) covers upgrading evmkit and reusing ethclient and abigen code. [Support and verification](status.md) records the v1 compatibility policy and tested deployment scope.

## Optional modules

Install the SDK using the [root README](../README.md). Add these modules when
your integration needs their tools or adapters.

| Module | Use it for |
| --- | --- |
| [cmd/evmkit](../cmd/evmkit/README.md) | Generate bindings, inspect transactions, and manage deployments |
| [cmd/evmkit-vet](../cmd/evmkit-vet/README.md) | Check Go code for common transaction handling mistakes |
| [indexer/orm](../indexer/orm/README.md) | Use Bun, GORM, or pgx transactions in indexer handlers |
| [journal/sql](../journal/sql/README.md) | Persist signed attempts and coordinate nonces |
| [signer](../signer/README.md) | Load keyfiles and mnemonics or integrate remote signers |

## Reference

- [Go API on pkg.go.dev](https://pkg.go.dev/github.com/bpradana/evmkit) covers exported declarations and signatures.
- [CLI reference](cli-reference.md) covers every command and subcommand, flags and defaults shown by the CLI, and the vet analyzers.
- [Project configuration schema](../config/schema.json) · [Deployment manifest schema](../deployment/schema.json) · [Explanation result fields](https://pkg.go.dev/github.com/bpradana/evmkit/explain#Result)

## Learn and troubleshoot

- [Error reference](errors.md) · [Troubleshooting](troubleshooting.md) · [FAQ](faq.md) · [Glossary](glossary.md)
- [Cookbook](cookbook.md) · [Advanced transactions and testing](advanced.md) · [Account abstraction](account-abstraction.md)
- [Why evmkit?](why-evmkit.md) · [Compare ethclient, abigen, and evmkit](compare-transaction-submission.md) · [Transaction architecture](architecture.md) · [Project tooling architecture](project-architecture.md) · [Benchmark and verification records](verification.md)
