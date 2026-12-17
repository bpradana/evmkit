# Configure, resolve, and explain

Use one optional project file to generate bindings, select verified networks,
and resolve deployments by alias. A Go program can use the configuration,
registry, and explainer independently.

## Quick start

Install the [published CLI](cli.md#install), then clone the matching source
tag for the example. Offline validation and generation can run with the RPC
environment variable unset.

```sh
evmkit_version=$(go version -m "$(command -v evmkit)" | awk '$1 == "mod" { print $3; exit }')
git clone --branch "$evmkit_version" --depth 1 https://github.com/bpradana/evmkit.git evmkit-examples
cd evmkit-examples/docs/examples/project-external
evmkit config validate
evmkit gen erc20
evmkit gen --check
```

Generation runs offline. It reads only local ABI and artifact files. A Go
service can keep these files in its own repository even when Solidity lives
elsewhere. The included ERC-20 workflow needs no Solidity compiler.

## Configuration reference

| Setting | Meaning |
| --- | --- |
| `version` | Required schema version, currently `1`. |
| `project.name` | Required project identifier. |
| `default_network` | Optional network selected when the caller omits one. |
| `networks.<name>.chain_id` | Expected chain ID. The client verifies providers before using them. |
| `networks.<name>.rpc` | Ordered HTTP(S) or WebSocket endpoint list. CLI `--rpc` replaces that list for the operation. |
| `contracts.<name>` | Exactly one local JSON `abi` or Foundry/Hardhat `artifact`, a Go `package`, and an `output` directory. Set `indexer: true` for typed subscriptions. |
| `deployments.directory` | Manifest directory relative to the project file. Defaults to `deployments`. |
| `transactions` | Optional exact `max_fee_wei`, `confirmations`, and `simulation` settings for application-owned writers. Network policies override supplied fields individually. |
| `storage` | Optional `postgres` or `mysql` driver and DSN for application use. |
| `indexers.<name>` | Network, finality, polling, retry and backfill options, plus aliases or explicit addresses and start blocks. Applications own indexer construction, handlers and migrations. |

An explicit `--config` wins over `EVMKIT_CONFIG`. Discovery starts at the
working directory and stops at the first repository boundary or filesystem
root. Project file paths resolve relative to its directory. Explicit
generator flags retain their existing working-directory semantics.

Use `${VAR}` or `${VAR:-default}` in RPC or DSN values. Expansion occurs
only when the selected operation asks for the value. `evmkit config validate`
checks structure without opening connections. `evmkit config show --network
production` omits all RPC URLs and DSNs, including credentials embedded
in paths and query strings. Use `evmkit config schema` for editor validation.
Applications can load the file with `config.Load`, select a network with
`Config.Network`, and resolve its providers using `Network.Endpoints`.

Use `evmkit init --project my-app` to write a minimal project file or
`evmkit init --module example.com/my-app` for the Go scaffold. Both
reject existing files. Existing flag-driven `evmkit gen --abi ... --pkg ...`
and `evmkit doctor RPC_URL` continue to work. Project diagnostics use
`evmkit doctor --network production`. Add `--database` to ping a
configured PostgreSQL or MySQL URL without running migrations.

## Use existing contracts

Run these commands in the [external contract example](examples/project-external/evmkit.yaml).
Set `ETHEREUM_RPC_URL` to an Ethereum RPC URL in your shell.

```sh
evmkit deployments import usdc --contract erc20 --address 0xA0b86991c6218b36c1d19D4a2e9Eb0cE3606eB48
evmkit deployments import usdt --contract erc20 --address 0xdAC17F958D2ee523a2206206994597C13D831ec7
evmkit deployments list
evmkit deployments verify --json
```

Use the generated package once for both deployments. Resolve aliases with
`deployment.Load` and `Manifest.Resolve`, then pass the record address to
the generated binding's `New` constructor. Call `Manifest.VerifyNetwork`
when connecting before using records against an RPC endpoint.

`evmkit contracts import ALIAS --contract DEFINITION --address ADDRESS
--fetch-abi --generate` explicitly fetches a verified interface using the
existing Sourcify and optional Etherscan integration. Configure a local ABI
path first. A successful download is cached without overwriting a local
file, and its provider, implementation and content hash are printed.
A registration failure can leave the cache available for inspection.
If verification is unavailable, supply a local ABI and omit `--fetch-abi`.

## Deploy and register a Foundry project

Use a local Anvil node and its disposable test account. In the
[Foundry example](examples/project-foundry/evmkit.yaml), set
`ANVIL_PRIVATE_KEY` to an account key from that local node.

```sh
forge build
evmkit gen Registry
forge script script/Deploy.s.sol:Deploy --broadcast --rpc-url http://127.0.0.1:8545 --private-key "$ANVIL_PRIVATE_KEY"
evmkit deployments import --foundry broadcast/Deploy.s.sol/31337/run-latest.json
evmkit deployments verify
cast send "$(evmkit deployments show Registry | jq -r .address)" 'register(bytes32)' \
  "$(cast keccak document)" --rpc-url http://127.0.0.1:8545 --private-key "$ANVIL_PRIVATE_KEY"
```

Supply the transaction hash printed by `cast send` to `evmkit explain HASH`.
Foundry names must match configured definitions. For factory creations,
enable `--trace` against a provider with `callTracer`. Import checks the
successful creation path and canonical receipt before recording the
transaction and block. Import an address without a transaction hash when
creation evidence is unavailable. Such records keep creation fields absent.

## Deployment identity and drift

The [manifest schema](../deployment/schema.json) describes the supported JSON. Each versioned JSON file binds an alias table to a network and chain ID.
Imports also record the genesis hash. Forks can share both chain ID and
genesis with the original chain. Use distinct network names and manifests
for those environments and verify against the intended endpoint.

`deployments show`, `history`, `diff`, and `export --format json|env` work
offline. `deployments verify` reads a selected block, rechecks its canonical
hash, and reports code, receipt, proxy, and ABI evidence separately. It
exits with status 1 for a mismatch and writes no manifests. A recorded
ABI hash refers to exact local artifact bytes and establishes local artifact
identity. Runtime code hash refers to the exact bytes observed on chain,
including metadata, linked libraries, and immutable values.

Replacing an alias requires `--replace` and preserves the previous record.
The CLI reports the old and proposed definitions and addresses on conflict.
Go callers can check `deployment.ErrConflict` after a conflicting manifest
update and `deployment.ErrUnknownStart` when source resolution needs an
explicit start block.
The writer uses a sibling lock and a same-directory replacement. Use a
filesystem with atomic rename and exclusive-create semantics. After an
interrupted process, remove a stale `.lock` only after confirming the writer
has stopped. Use a separate manifest for ephemeral local deployments.
Manifests are suitable for version control and should contain no credentials.

For proxies, registry metadata can record the expected implementation,
kind, and explicit upgrade history. Verification follows supported minimal,
EIP-1967 implementation, and beacon proxies. The slot alone cannot
distinguish UUPS and transparent proxies. Historical ABI selection uses a
recorded upgrade strictly before the target transaction and checks the
retained artifact fingerprint. A call within an upgrade transaction or a
proxy with incomplete history may only have candidate decoding.

## Explain transactions and simulations

```sh
evmkit explain "$TX_HASH" --network production
evmkit explain "$TX_HASH" --network production --json --trace
evmkit explain "$TX_HASH" --rpc "$EVM_RPC" --abi abi/Registry.json
```

No database or project file is required for hash-based explanation. The
version 1 JSON result includes submission visibility, signed calldata,
canonical receipt evidence, decoded event arguments, and raw amounts in
lossless form. Gas times effective gas price gives the execution fee.
Rollup fees can include charges outside that calculation.

A receipt proves a revert status when the block matches the provider's
canonical view. An original revert reason requires execution evidence.
Optional call tracing may decode Solidity standard errors and custom
errors from the applicable ABI. Unsupported traces, timeouts, and
oversized responses leave the basic explanation available. The explainer
does not silently replay historical transactions. Use `explain.Simulate`
for a clearly labeled `eth_call` at a selected state, or `explain.ByKey`
with an existing store to compare replacement attempts. The CLI accepts
`explain --idempotency-key KEY --sender ADDRESS --store URL --json`;
project storage can supply the URL. Optional
`--remote-abi` requests current verified interfaces and marks mined uses
as candidates when historical identity is uncertain. With `--token-metadata`
the explainer also makes RPC calls for current ERC-20 symbols and decimals.
Treat those display values as current observations. The receipt evidence
still carries the exact raw amounts.

Token movements are descriptions of standard log shapes. Raw ERC-20
quantities, ERC-721 token IDs, and ERC-1155 quantities remain exact.
Display metadata and complete state-diff reconciliation require additional
evidence. Missing RPC data does not establish a dropped transaction.

## Resolve indexer sources

Use the [ORM reference application](../indexer/orm/examples/project/main.go)
with the existing schema and database setup in the [indexer guide](indexer.md).

```sh
go run ./indexer/orm/examples/project -mode bun \
  -manifest path/to/deployments/production.json -deployment Registry
```

Set `EVM_RPC` and `EVM_INDEXER_DSN` before running. Pass `-once` to stop after backfill, or `-from BLOCK`
for an explicit starting block. Otherwise `Manifest.IndexerSource` verifies
the recorded creation evidence and uses its block. When the evidence is
missing, supply a start explicitly. The application's generated handler
and Bun transaction remain unchanged. The indexer still detects changes
to registered addresses, start blocks and filter signatures. Use a new
projection version and a replay strategy when handler semantics or ABI
interpretation change without changing those source properties. The native ORM example binds its
projection version to the recorded ABI fingerprint.

## Troubleshooting and migration

- A missing secret at generation time usually means a network-dependent
  command was selected. Run `evmkit gen NAME` with a local artifact to work offline.
- A chain or genesis mismatch means the chosen provider and manifest
  describe different network identities. Select the intended network and provider.
- An incomplete verification result leaves unknown fields explicit.
  Supply a creation transaction, or retain an explicit indexer start block.
- Existing programs can continue constructing clients, bindings, and
  indexers in Go. No existing configuration file migration is required.
