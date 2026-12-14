# Sending the same ERC-20 payment three ways

The examples send `amount` raw token units to `recipient`. Each uses the same ERC-20 contract address and signing account.

| Step | ethclient | abigen | evmkit |
| --- | --- | --- | --- |
| Encode | Pack the ABI with `spec.Pack("transfer", recipient, amount)`. | Call the generated `Transfer` method. | Call `tokens.ERC20(client, tokenAddress).WithWallet(wallet).Transfer`. |
| Prepare | Read the nonce, estimate gas, choose fees, and sign a transaction. | Supply `bind.TransactOpts` and let the binding construct and submit the transaction. | The wallet simulates the call, estimates fees and gas, then serializes nonce allocation within the client. |
| Recover | Store and recover signed bytes in the application. | Use a custom submission path or wrap the backend to persist the signed transaction. | Use `evmkit.Key(paymentID)` and a durable journal. |
| Confirm | Poll for the receipt and check status and confirmation depth. | Use `bind.WaitMined` and check its receipt, then verify the depth required by your application. | Use `Pending.Wait` with the configured confirmation depth. |

For an ERC-20 write with evmkit, bind the token to the wallet, submit the transfer with a stable payment ID, then wait for its receipt. See the [runnable token example](examples/erc20/) for token calls and the [runnable recovery example](examples/payments/payment_test.go) for a wallet send that survives a lost RPC response.

Choose ethclient for direct control over the RPC and transaction fields. Choose abigen for generated Go APIs that fit the go-ethereum binding ecosystem. Choose evmkit when the application needs simulation, journaled sends, and confirmation tracking through the same wallet API. An existing abigen binding can still use evmkit as its RPC backend.

**Next** · [Migrate an existing Go project](migration.md)
