# Recover a payment after a lost RPC reply

Run the command from a Go module that depends on evmkit. [Scratch module setup](../README.md#prepare-a-module-for-test-examples)

```sh
go test -mod=mod github.com/bpradana/evmkit/docs/examples/payments -run '^TestRecoverPayment$' -v
```

[The test](payment_test.go) starts with Alice and Bob funded on a local chain. It drops the RPC reply after the node accepts Alice’s payment to Bob. Because the broadcast outcome is uncertain, the test submits the same payment a second time using the original business ID. It compares both transaction hashes before mining. Bob’s final balance increases by exactly two ETH.

[The helper](payment.go) returns the pending handle alongside a typed error, so a caller can preserve the signed hash and keep waiting. The test’s memory journal survives only for the duration of the test. In an application, configure a durable journal and preserve the business ID across retries and restarts. [Production journal setup](../../journals.md)
