# Advanced transactions and local testing

## Simulate temporary state

Use `Client.CallWithOverrides` for an `eth_call` with temporary account or block state. `CallOverrides.State` is keyed by account address and accepts go-ethereum's `OverrideAccount`. Use `StateDiff` to replace individual slots and `State` to replace the whole storage map.

```go
data, err := client.CallWithOverrides(ctx, call, evmkit.CallOverrides{
	State: evmkit.StateOverrides{
		sender: {
			Balance: units.Ether("10"),
		},
	},
}, evmkit.Latest)
```

`Client.SimulateV1` runs batches of sequential calls in simulated blocks. `Wallet.SimulateWithOverrides` returns the output and measured gas use of one transaction. These methods require an RPC that supports the corresponding override and simulation requests. The simulation never commits state.

## Test against an Anvil fork

Install Foundry Anvil and configure an upstream RPC that can serve historical state when a fork block is supplied.

```go
forkBlock := uint64(22_000_000)
node := evmtest.NewAnvil(t, evmtest.AnvilConfig{
	ForkURL:   os.Getenv("EVM_FORK_RPC"),
	ForkBlock: &forkBlock,
})

client := node.Client()
```

Use `Impersonate` and `StopImpersonating` for node-signed `eth_sendTransaction` calls. `SetBalance` and `SetStorage` modify the local Anvil node. The fixture binds Anvil to loopback and uses chain ID 31337.

## Submit newer transaction types

Construct a go-ethereum `types.SetCodeTx` or `types.BlobTx` and submit it through `wallet.SendTyped`. Supply the nonce, gas limit, fee caps, and the appropriate authorization list or complete blob sidecar. The wallet checks the signed transaction and journals its bytes before broadcast. Manage these manually allocated nonces with the rest of your sender's transactions.

`wallet.SignSetCodeAuthorization` signs a chain-bound EIP-7702 authorization for the supplied nonce and delegate. A zero delegate requests revocation. Use the authority's nonce for the authorization and the transaction sender's nonce for the outer transaction. When the authority is also the sender, follow EIP-7702's nonce increment rule.

For EntryPoint v0.7 smart accounts, use `userop.New(bundlerRPC, entryPoint)` to estimate a user operation, submit the account's signed operation, and retrieve its receipt. Use a bundler that supports that EntryPoint. Supply the account-specific signature and any factory or paymaster data before submission.

## Trace RPCs and transaction broadcasts

Create instrumentation with `middleware.OpenTelemetry(tracer, meter)`. Install its `RPC` middleware for each endpoint to record request and broadcast spans and provider latency. Pass the returned callbacks to `evmkit.WithHooks` to count retries, failovers, and acknowledged sends. If you already use hooks, compose the callbacks before configuring the client.
