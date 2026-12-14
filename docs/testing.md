# Testing with evmtest

Use `evmtest.New(t)` to start a local EVM in the Go test process. Each test chain has its own client and state. `Account(name)` provides a deterministic test signer, and the test owns the chain’s cleanup. Block production is manual so tests can control when transactions are included.

| Backend | Use it for |
| --- | --- |
| Simulated chain | Fast, isolated wallet and contract tests with controllable mining |
| Anvil | Forks, real deployed contracts, impersonation, storage overrides, and Foundry scripts |
| FakeRPC or RPC replay | Deterministic provider behavior, malformed responses, batching, and error handling |

## Test a send through inclusion

<!-- go:check (t *testing.T) -->
```go
chain := evmtest.New(t)
wallet := chain.Client().WithSigner(chain.Account("alice"))
recipient := chain.Account("bob").Address()

pending := wallet.Send(t.Context(), evmkit.Tx{
	To:    recipient,
	Value: units.Ether("1"),
}, evmkit.Key("local-payment"))

if err := pending.Err(); err != nil {
	t.Fatal(err)
}

chain.Mine(1)

if _, err := pending.Wait(t.Context()); err != nil {
	t.Fatal(err)
}

evmtest.AssertBalance(t, chain, recipient, units.Ether("10001"))
```

Call `Mine` before waiting for a successful send when the test controls block production. `Warp` advances the simulated block clock. `Snapshot` returns a block hash that can be supplied to `ForkFrom` when testing alternate chain history.

## Exercise ambiguous broadcasts

`DropNextBroadcast` discards a broadcast before it reaches the node. `TimeoutAfterAccept` lets the node accept it and hides the response from the client. Use the latter to verify that retrying with the same business key produces the same hash and only one credit. [Runnable payment recovery test](examples/payments/payment_test.go)

## Script an RPC response

`evmtest.FakeRPC` implements `evmkit.Transport`. Set responses with `On(method).Return(value)` and provider errors with `On(method).Fail(failure)`. Register an `eth_chainId` response for client construction. Inspect `Requests()` to verify the method, block reference, or arguments your code sent. This approach is useful for ABI decoding and provider errors because it requires no node or external service.

## Run tests in your project

Add the package to your Go module, then run your application tests as usual.

```sh
go get github.com/bpradana/evmkit/evmtest@latest
go test ./...
```

To run evmkit’s published examples, follow the [scratch module setup](examples/README.md#prepare-a-module-for-test-examples). For evmkit’s own CI and adapter suites, see the [contribution guide](../CONTRIBUTING.md).

## Gas snapshots

Call `evmtest.GasSnapshot(t).Check("token-transfer", receipt)` after waiting for a real test transaction. Create the baseline with `EVMKIT_UPDATE_GAS=1 go test ./...` and commit the JSON file under `testdata/gas`. Subsequent runs fail if the gas usage increases. Keep the hardfork and fork height fixed for the comparison.

Anvil also exposes `Account("alice")` and `Mine(n)`, so wallet tests can share the account setup, `AssertBalance`, and `AssertTokenBalance` with the simulated chain. Pass a receipt and a decoder to `AssertEmitted` when the test needs to verify an event without polling the network.


## Record and replay RPCs

Pass `evmtest.RecordRPC(nil)` to `WithTransport` to capture an HTTP JSON-RPC test run. Serialize `recorder.Records()` to a fixture with `encoding/json`. In CI, load the fixture and use `evmtest.ReplayRPC(records)` as the transport. Replay matches the methods and parameters in order and rewrites request IDs for the current run. Use `Remaining()` to verify that the test consumed the whole recording.

Capture read-only sessions against a pinned block when possible and review request and response bodies before committing a recording. Bodies can contain signed transactions or private application data. [Batch replay test](../evmtest/replay_test.go)

## Cache state for an Anvil fork

Use a fixed `ForkBlock` and set `AnvilConfig.ForkCacheDir` for the first run. The helper caches upstream JSON-RPC reads on disk, scoped by upstream URL and fork height. On later runs set `ForkOffline: true` with the same fork configuration. Captured reads stay local, and a missing read returns an error identifying the RPC method. The cache contains the state exercised by the first test, so rerun online when a new test needs additional state.

**Next** · [Troubleshooting](troubleshooting.md)
