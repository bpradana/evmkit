# Testing with evmtest

Use `evmtest.New(t)` to start a local EVM in the Go test process. Each test chain has its own client and state. `Account(name)` provides a deterministic test signer, and the test owns the chain’s cleanup. Block production is manual so tests can control when transactions are included.

## Test a send through inclusion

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
