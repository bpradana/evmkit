# evmkit CLI

Generate Go bindings, inspect EVM state, track contract deployments, and
diagnose transactions from a terminal. ABI encoding and generation from
local artifacts work offline. Chain reads and verification require an RPC
endpoint for the intended network.

[Command and flag reference](../../docs/cli-reference.md#evmkit)

## Install

Use Go 1.26 or newer and put the Go binary directory on your `PATH`.
Prebuilt archives include both `evmkit` and `evmkit-vet`.

```sh
go install github.com/bpradana/evmkit/cmd/evmkit@latest
evmkit help
evmkit gen --help
```

[Release archives](https://github.com/bpradana/evmkit/releases) · [Verify artifacts](../../CONTRIBUTING.md#verify-release-assets)

## Generate bindings from an ABI

Run these commands from a project with a compiled Vault artifact at the
given path. The bindings use evmkit’s client for reads and accept a wallet
for writes. The second command checks whether the committed output matches
the artifact, which is useful in CI.

```sh
evmkit gen --abi ./out/Vault.sol/Vault.json --pkg vault --out ./bindings/vault
evmkit gen --check --abi ./out/Vault.sol/Vault.json --pkg vault --out ./bindings/vault
```

Use `--indexer` to generate typed event subscriptions, `--geth --type Vault`
for standard go-ethereum bindings, or `--dir ./out --out ./bindings` to
generate from a directory of artifacts. [Binding guide](../../docs/cli.md#generate-bindings)

## Diagnose and query an RPC

Set `EVM_RPC` to an endpoint for the network you intend to query. The first
command probes provider capabilities. The others show a balance in wei and a
receipt for a transaction hash on that network.

```sh
export EVM_RPC=https://ethereum-rpc.publicnode.com
evmkit doctor "$EVM_RPC"
evmkit balance 0x000000000000000000000000000000000000dEaD
evmkit receipt "$TX_HASH"
```

Use `--block` on state queries to inspect a specific height or a supported
tag. Provider access to historical state and finality tags varies by network.

## Configure a project and verify deployments

An optional `evmkit.yaml` names your networks and contract artifacts. To try
it offline, run these commands in the
[external-contract example directory](../../docs/examples/project-external).

```sh
evmkit config validate
evmkit gen erc20
evmkit gen --check
```

Once the example’s `ETHEREUM_RPC_URL` is configured, import and verify an
address on the project network. The verification command reports mismatches
with exit status 1. An import writes the manifest, so run it in a checkout
where you want to keep the record.

```sh
evmkit deployments import usdc --contract erc20 --address 0xA0b86991c6218b36c1d19D4a2e9Eb0cE3606eB48
evmkit deployments list
evmkit deployments verify --json
```

Use `--config` to select a file explicitly. `EVMKIT_CONFIG` can supply the
path when that flag is omitted. [Project configuration and manifests](../../docs/project.md)

## Explain a transaction

Set `TX_HASH` to a transaction on the configured chain. Supply its contract
ABI when you have it, and request JSON for programmatic inspection.

```sh
evmkit explain "$TX_HASH" --rpc "$EVM_RPC" --abi ./out/Vault.sol/Vault.json --json
```

Use `--trace` with a provider that supports the required call tracer.
`--token-metadata` reads current token symbol and decimal values. An
explanation can return success with partial evidence, so check its status and
limitations before drawing conclusions. [Explanation guide](../../docs/project.md#explain-transactions-and-simulations)

## Inspect a running integration

| Task | Command | Requirement |
| --- | --- | --- |
| Inspect index progress and failures | `evmkit indexer status --name NAME`, `evmkit indexer failures --name NAME` | Set `EVM_RPC` and `EVM_INDEXER_STORE` to the integration’s RPC and database URL. |
| List unresolved transaction attempts | `evmkit journal ls --chain-id ID --from SENDER` | Set `EVM_JOURNAL` to the migrated PostgreSQL or MySQL store. |
| Preview nonce repair | `evmkit journal repair --chain-id ID --from SENDER --rpc "$EVM_RPC"` | Repair previews by default. `--execute` can rebroadcast and `--fill-gaps` explicitly authorizes gap-filling transfers. |
| Send an occasional transaction | `evmkit send RECIPIENT --chain CHAIN --value WEI --wait` | Set the RPC endpoint and provide a testnet signer through the configured `--key-env` variable before trying a live send. |

Use the SDK with a durable journal for payments that must be recoverable
across worker restarts. Inspect an uncertain outcome before submitting a new
transaction. [Journal operations](../../docs/cli.md#inspect-or-repair-a-transaction-store) · [Production recovery](../../docs/recovery.md)
