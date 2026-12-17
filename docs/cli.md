# Command-line tools

## Install

With Go 1.26 or newer, install the executable from any directory.

```sh
go install github.com/bpradana/evmkit/cmd/evmkit@latest
```

Go installs the executable in `GOBIN`, or the `bin` directory under the first entry in `GOPATH` when `GOBIN` is unset. Use `go env GOBIN GOPATH` to find the directory and add it to your shell’s `PATH` if needed. Run `evmkit help` to verify the installation.

Pin the CLI and SDK to the same release for reproducible binding generation. Both tools are also available in the release archives. [Downloads](https://github.com/bpradana/evmkit/releases) · [Verify release assets](../CONTRIBUTING.md#verify-release-assets)

Use two dashes for long options, such as `--abi`. Use `evmkit help` to list commands, `evmkit <command> -h` for command help, or `evmkit completion --help` for shell completions.

## Environment variables

| Variable | Use |
| --- | --- |
| `EVM_RPC` | Default RPC endpoint for commands that read or submit against a network. Pass `--rpc` where supported to select an endpoint explicitly. |
| `EVMKIT_CONFIG` | Explicit project configuration file when `--config` is omitted. |
| `EVM_JOURNAL` | Default PostgreSQL or MySQL URL for `evmkit journal`. |
| `EVM_INDEXER_STORE` | Default PostgreSQL or MySQL URL for `evmkit indexer`. |
| `EVM_PRIVATE_KEY` | Default signer variable for `evmkit send`. Use `--key-env` to select another variable. |
| `PRIVATE_KEY` | Default signer variable for `evmkit journal repair --execute`. Use `--key-env` to select another variable. |
| `ETHERSCAN_API_KEY` | Enables Etherscan fallback for verified ABI lookups. |

See the [CLI reference](cli-reference.md) for the complete command tree and flags.

## Diagnose an RPC

```sh
evmkit doctor --timeout 20s "$EVM_RPC"
```

The command prints the chain ID, head, connection time, and whether its probes for pending blocks, trace calls, and historical state succeeded. An unsuccessful probe can mean the provider rejected that request, the state is unavailable, or the diagnostic deadline expired. The historical state probe covers one sampled block. Use an expected chain preset in the application even after the diagnostic connects successfully.

## Generate bindings

From the Go module that will contain the generated code, add the evmkit library dependency. The example uses the ABI artifact at `out/Vault.sol/Vault.json` in your contract project.

```sh
go get github.com/bpradana/evmkit@latest
```

```sh
evmkit gen --abi ./out/Vault.sol/Vault.json --pkg vault --out ./bindings/vault

evmkit gen --abi ./out/Vault.sol/Vault.json --pkg vault --out ./bindings/vault --check
```

`--abi` accepts a JSON ABI, a compiled artifact, or a Solidity source accepted by the installed `solc`. `--pkg` is the generated package name, and `--out` is the destination directory. The generator emits evmkit bindings by default. Use `--geth --type Vault` for standard go-ethereum bindings.

The generator writes `bindings.go` and an offline ABI and selector test in `bindings_test.go`. Run `go test ./bindings/vault` to run that test. Add separate tests for behavior such as access control or state transitions. If the destination already has a handwritten `bindings_test.go`, the generator keeps that file. `--watch` regenerates after input changes. `--check` checks the generated files for missing or stale output.

Native bindings use the input names from the ABI in Go method and constructor signatures. Unnamed inputs and names that are invalid Go identifiers get positional names such as `arg0`. The generator adds numeric suffixes to resolve conflicts with other inputs or generated parameters. For a proxy deployment, generate from the implementation ABI and bind the generated package to the proxy address.

## Inspect a transaction

```sh
evmkit tx --rpc "$EVM_RPC" --abi ./out/Vault.sol/Vault.json "$TX_HASH"
```

The output includes the sender, recipient, nonce, value in wei, and pending status. For a mined transaction it includes the receipt. Use `--abi` to decode the method and arguments when calldata contains a matching selector. Add `--trace` when the provider supports `debug_traceTransaction`. Pass flags before or after the hash.

## Inspect or repair a transaction store

Set `EVM_JOURNAL` to a PostgreSQL or MySQL URL for an already migrated store.
MySQL URLs use the form `mysql://user:password@host:3306/database`. Percent-encode
reserved characters in credentials. MySQL TLS verifies the server by default.
For a disposable local server, append `?tls=false` if needed. Keep credentials
in the environment.

```sh
evmkit journal ls --chain-id 84532 --from "$SENDER"
evmkit journal repair --chain-id 84532 --from "$SENDER" --rpc "$EVM_RPC"
```

The list shows hashes, nonces and submission states for unresolved attempts.
The repair preview queries the sender and prints a recovery plan without a
signer. Add `--execute` and load the selected signer's key using `--key-env`
to rebroadcast stored signed transactions. Add `--fill-gaps` with `--execute`
to authorize gas-consuming self-transfers. [Transaction recovery](recovery.md)

## Inspect state and encode calldata

```sh
evmkit balance --block latest "$ADDRESS"
evmkit call --abi ./out/Vault.sol/Vault.json "$VAULT" totalAssets
evmkit selector 'transfer(address,uint256)'
evmkit abi encode --abi ./ERC20.json transfer "$RECIPIENT" 100
evmkit abi decode --abi ./ERC20.json transfer "$RETURN_DATA"
evmkit abi revert --abi ./ERC20.json "$REVERT_DATA"
```

Set `EVM_RPC` or pass `--rpc` for network reads. Balances are printed in wei. Pass decimal or hexadecimal integers, hexadecimal byte strings, and JSON arrays for array and tuple arguments. Use canonical Solidity types in selector signatures.

## Generate a directory of artifacts

```sh
evmkit gen --dir ./out --out ./bindings
```

Directory generation searches for JSON artifacts with ABI arrays and derives one package name per artifact. Use unique artifact basenames. Add `--check` to verify committed generated files.

Place this directive in the package that owns the bindings. For reproducible generation, replace `@latest` with the release your project uses.

```go
//go:generate go run github.com/bpradana/evmkit/cmd/evmkit@latest gen --abi ../../out/Vault.sol/Vault.json --pkg vault --out .
```

Native bindings include method NatSpec notices when the artifact provides them. Events with indexed fields also have a typed `FilteredEvents` method. Pass a slice of accepted values for each field, or nil for a wildcard.


## Start a project

```sh
evmkit init --module example.com/payments --dir ./payments
cd payments
go mod tidy
go test ./...
make bindings
make gen-check
```

The starter tests a native payment against an in-process chain. The example app reads the Ethereum head using the endpoint in `EVM_RPC`. Copy the value from `.env.example` into your shell environment to run it. The Makefile generates bindings from the included sample ABI and checks that regeneration is unnecessary.

Cobra also generates shell completions. For Bash, run `evmkit completion bash` and install the output in your shell's completion directory.

## Generate bindings for a verified deployment

```sh
evmkit gen --address 0x1234567890123456789012345678901234567890 \
  --chain base --pkg vault --out ./bindings/vault
```

The generator fetches the ABI from Sourcify. Set `ETHERSCAN_API_KEY` to enable the Etherscan V2 fallback. The chain preset selects the RPC used for EIP-1967 and standard EIP-1167 proxy resolution. Override the endpoint with `--rpc` when needed, or use a numeric chain ID.

Bind the generated reader or writer to the requested address. For a proxy this is the proxy address, even though the ABI comes from its implementation. Verified ABI lookup provides an interface, so use a local build artifact if you also need deployment bytecode. Pin an ABI file in version control for offline generation and repeatable CI checks.

## Inspect and submit transactions

```sh
evmkit nonce "$OWNER" --block pending
evmkit storage "$VAULT" 0x0 --block finalized
evmkit receipt "$TX_HASH"
evmkit tx "$TX_HASH" --trace --abi ./out/Vault.sol/Vault.json
evmkit selector lookup 0xa9059cbb
```

The trace command needs an RPC provider with `debug_traceTransaction` support. The supplied ABI annotates calls to the original destination. Other frames retain their raw input and output alongside gas and error information. Selector lookup returns candidates because distinct signatures can share a selector.

For a one-off native transfer, configure `EVM_RPC` and `EVM_PRIVATE_KEY` in the process environment, then run `evmkit send "$RECIPIENT" --chain base --value 1000000000000000 --wait`. The value is in wei. Save the printed hash before deciding whether a timed-out or interrupted call needs recovery. Each CLI invocation has its own in-memory journal. Use the Go wallet with a durable journal for retryable application payments.


## Run a Foundry development loop

```sh
evmkit dev --script script/Deploy.s.sol:Deploy \
  --artifacts out --bindings bindings --addresses deployment/local.env
```

Install Foundry with both `forge` and `anvil` available on your path. The command starts a loopback Anvil process, funds a disposable signer, runs the script against the local node, and prints the RPC URL and created contract addresses. Use `--fork-url` and `--fork-block` to deploy onto a local fork. A `.go` address path writes constants in the package selected by `--address-package`.

Run `forge build` when Solidity sources change. The development loop observes updates in the artifact directory and regenerates bindings until interrupted. It runs the deployment script once per session.

## Check transaction handling with evmkit-vet

Install the analyzer with `go install github.com/bpradana/evmkit/cmd/evmkit-vet@latest`. The [analyzer reference](cli-reference.md#evmkit-vet) lists all eight analyzers, including address and key literals, discarded pending results, unkeyed sends, unbounded waits, amount conversions, and settlement checks.

```sh
go vet -vettool="$(command -v evmkit-vet)" \
  -settlement.require-wait-policy ./...
```

The optional settlement check requires an explicit policy when `Wait` uses the chain default. It analyzes local syntax and types, so a policy supplied by another function may need a project-specific convention.

## Configure and inspect a project

`evmkit config validate`, `config show`, and `config schema` work offline.
Use `evmkit gen [CONTRACT]` to generate configured bindings. A global
`--config` overrides discovery and `EVMKIT_CONFIG`.

`deployments list`, `show`, `diff`, `history`, and `export` read local
metadata. `deployments import` writes only after collecting chain evidence.
`deployments verify` exits 1 for a reported mismatch and can emit JSON.
`explain HASH --json` can return a partial explanation with exit status 0
when an ABI, receipt, or optional trace is unavailable. The result status
and limitations indicate the missing evidence.

See the [project toolkit guide](project.md) for runnable workflows.

**Next** · [Contracts and bindings](contracts.md)


## Payment and indexer starters

`evmkit init --template payments|indexer --module example.com/app` creates a
local PostgreSQL Compose service, migration entry point, worker, and an
offline test. Use `evmkit doctor RPC_URL --store "$DATABASE_URL"` to probe
pending, safe, and finalized blocks and check the journal schema.
`evmkit journal ls --state pending --plan` adds nonce gaps and a repair preview.
Use `evmkit gen --dir out --out bindings --watch` to follow Foundry or Hardhat
artifacts in a directory. [Payments tutorial](payments-15-minutes.md)
