# Deploy and read a contract on the test chain

```sh
go test ./docs/examples/deployment -run '^TestDeployThenReadAnswer$' -v
```

[The example](deployment.go) uses a small initialization program that installs runtime bytecode. The runtime returns the ABI word for 42. [The test](deployment_test.go) sends the deployment, mines a block, and uses the address from the receipt to bind the ABI. The final read uses `contract.Call[*big.Int]` and checks the decoded value.

For your own contract, use initialization bytecode from the compiler artifact and supply the constructor arguments in ABI order. Use the deployed contract ABI for reads and writes. [Contract guide](../../contracts.md) · [Generate bindings](../../cli.md#generate-bindings)
