# Command-line tools

## Install

With Go 1.25 or newer, install the executable from any directory.

```sh
go install github.com/bpradana/evmkit/cmd/evmkit@latest
```

Go installs the executable in `GOBIN`, or the `bin` directory under the first entry in `GOPATH` when `GOBIN` is unset. Use `go env GOBIN GOPATH` to find the directory and add it to your shell’s `PATH` if needed. Run `evmkit help` to verify the installation.

Run these commands from your own project. For reproducible builds, replace `@latest` with the module version you use in your application.

Use two dashes for long options, such as `--abi`. Use `evmkit help` to list commands, `evmkit <command> -h` for command help, or `evmkit completion --help` for shell completions.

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

## Inspect or repair a Redis journal

```sh
export EVM_JOURNAL=redis://127.0.0.1:6379/0

evmkit journal ls \
  --chain-id 84532 --prefix evmkit --from "$SENDER"
```

`ls` only prints hashes, nonces, and state for open entries. Check the chain ID, prefix, and sender before running a repair.

```sh
evmkit journal repair \
  --chain-id 84532 --prefix evmkit --rpc "$EVM_RPC" --key-env PRIVATE_KEY
```

`repair` can broadcast stored transactions and submit self-transfers to fill nonce gaps. The selected key must match the account you intend to repair. For SQL journals, call `Wallet.Repair(ctx)` with your application’s configured store. [Journal recovery](journals.md#recover-after-an-interruption)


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

For reproducible generation, place this directive in the package that owns the bindings and pin the CLI module version your project uses.

```go
//go:generate go run github.com/bpradana/evmkit/cmd/evmkit@v0.2.0 gen --abi ../../out/Vault.sol/Vault.json --pkg vault --out .
```

Native bindings include method NatSpec notices when the artifact provides them. Events with indexed fields also have a typed `FilteredEvents` method. Pass a slice of accepted values for each field, or nil for a wildcard.
