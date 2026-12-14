# Advanced transactions and local testing

## Simulate temporary state

Use `Client.CallWithOverrides` for an `eth_call` with temporary account or block state. `CallOverrides.State` is keyed by account address and accepts go-ethereum's `OverrideAccount`. Use `StateDiff` to replace individual slots and `State` to replace the whole storage map.

<!-- go:check (ctx context.Context, client *evmkit.Client, call evmkit.Call, sender common.Address) error -->
```go
data, err := client.CallWithOverrides(ctx, call, evmkit.CallOverrides{
	State: evmkit.StateOverrides{
		sender: {
			Balance: units.Ether("10"),
		},
	},
}, evmkit.Latest)
if err != nil {
 return err
}

fmt.Printf("%x\n", data)

return nil
```

`Client.SimulateV1` runs batches of sequential calls in simulated blocks. `Wallet.SimulateWithOverrides` returns the output and measured gas use of one transaction. These methods require an RPC that supports the corresponding override and simulation requests. The simulation never commits state.

## Test against an Anvil fork

Install Foundry Anvil and configure an upstream RPC that can serve historical state when a fork block is supplied.

<!-- go:check (t *testing.T) -->
```go
forkBlock := uint64(22_000_000)
node := evmtest.NewAnvil(t, evmtest.AnvilConfig{
	ForkURL:   os.Getenv("EVM_FORK_RPC"),
	ForkBlock: &forkBlock,
})

client := node.Client()
t.Log(client.ChainID())
```

Use `Impersonate` and `StopImpersonating` for node-signed `eth_sendTransaction` calls. `SetBalance` and `SetStorage` modify the local Anvil node. The fixture binds Anvil to loopback and uses chain ID 31337.

## Submit newer transaction types

Use `Wallet.Send` with `Tx.AuthorizationList` for EIP-7702, or a complete `Tx.BlobSidecar` for EIP-4844. The wallet uses its normal simulation, gas estimation, nonce allocation, fee selection, and journal. Set `Tx.MaxFeePerBlobGas` to choose a blob fee cap explicitly. The default is twice the provider's reported blob base fee.

`Wallet.SendTyped` accepts a prepared go-ethereum transaction and checks that its nonce matches the wallet allocator. If the authority also pays for an EIP-7702 transaction, serialize the authorization and send with other sends from that account. Wait for inclusion before signing another transaction from the authority.

`wallet.SignSetCodeAuthorization` signs a chain-bound EIP-7702 authorization for the supplied nonce and delegate. A zero delegate requests revocation. Use the authority's nonce for the authorization and the transaction sender's nonce for the outer transaction. When the authority is also the sender, follow EIP-7702's nonce increment rule.

For EntryPoint v0.7 smart accounts, use `userop.New(bundlerRPC, entryPoint)` to estimate a user operation, submit the account's signed operation, and retrieve its receipt. Use a bundler that supports that EntryPoint. Supply the account-specific signature and any factory or paymaster data before submission.

## Trace RPCs and transaction broadcasts

Create instrumentation with `middleware.OpenTelemetry(tracer, meter)`. Pass the result to `evmkit.WithTelemetry` to instrument every configured endpoint and receive retry, failover, and acknowledged-send metrics. Existing `WithHooks` callbacks run alongside telemetry callbacks.

**Next** · [Account abstraction](account-abstraction.md)
