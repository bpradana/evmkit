# Getting started

## Install and choose a network

Use Go 1.26 or newer. In your application’s module, run `go get github.com/bpradana/evmkit@latest`. Set an RPC endpoint for the network you intend to query. Ethereum and Ethereum Sepolia are separate networks with different chain IDs and balances.

Use `Dial(ctx, url)` to learn the chain ID from a reachable endpoint. Pass `WithChain(chains.Ethereum())`, `WithChain(chains.Sepolia())`, or another preset when the application expects a particular network. A mismatch returns `ErrWrongChain`. [Configuration and presets](configuration.md)

The [README quick start](../README.md#quick-start) reads a balance on Ethereum mainnet. The [runnable balance example](examples/balance/main.go) also prints the chain ID and block height.

## Addresses and amounts

Most APIs take `common.Address` from go-ethereum. Use `evmkit.ParseAddress` for command-line arguments, environment variables, and other external input. It validates the hex length and the EIP-55 checksum for mixed-case input. Use `MustAddress` for values fixed in source because it panics on invalid input.

Native balances are `*big.Int` values in the chain’s smallest unit. On ETH-denominated networks, use `units.FormatEther` to display a balance and `units.Parse(text, 18)` to validate a user-entered decimal amount. `units.Ether("0.01")` is convenient for constants. For ERC-20, use the contract’s own [decimals](contracts.md#read-and-transfer-erc-20-tokens).

## Read consistent state

State reads default to the provider’s latest block. Capture one block height and reuse it when you need several balances or calls from the same point in the chain.

<!-- go:check (ctx context.Context, client *evmkit.Client, address common.Address) error -->
```go
height, err := client.BlockNumber(ctx)
if err != nil {
	return err
}

block := evmkit.AtBlock(height)

balance, err := client.Balance(ctx, address, block)
if err != nil {
	return err
}

fmt.Println(height, units.FormatEther(balance))

return nil
```

`AtHash` selects a specific block hash. `Safe`, `Finalized`, and `PendingBlock` select RPC block tags. Tag support and historical state retention vary by provider. For reads important to settlement, choose a finalized view where the network supports it.

## Resolve an ENS name

Call `Client.ENS(ctx, "example.eth")` before passing the resolved address to balance or transaction code. ENS uses Ethereum mainnet. For other chains, configure `WithENSRPC` or supply a mainnet client with `WithENSResolver`. The resolver accepts normalized ASCII names and caches successful results for five minutes. Use the resolved address explicitly when displaying or recording a payment destination.

## Reuse and close the client

Create one client per network and share it across requests and wallets. Use request-scoped contexts with deadlines. The per-attempt RPC timeout and the caller’s overall deadline serve different purposes. `Client.Close` cancels outstanding operations and waits for tracked work to exit. Close the client when the application shuts down. [Timeouts and lifecycle](configuration.md#timeouts-retries-and-lifecycle)

**Next** · [Concepts](concepts.md)
