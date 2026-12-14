# Command-line tools

## Install

With Go 1.26 or newer, install the executable from any directory.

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

`--abi` accepts a JSON ABI, a compiled artifact, or a Solidity source accepted by the installed `solc`. `--pkg` is the generated package name, and `--out` is the destination directory. The file is named `bindings.go`. The generator emits evmkit bindings by default. Use `--geth --type Vault` for standard go-ethereum bindings. `--watch` regenerates after input changes. `--check` exits unsuccessfully when the existing output differs.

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
