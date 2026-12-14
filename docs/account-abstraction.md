# Account abstraction and signed permissions

## Delegate an account with EIP-7702

Use the authority’s wallet to sign a chain-bound authorization for audited delegate code. Set `selfPaid` to true in `SignPendingSetCodeAuthorization` if the authority sends the outer transaction. When another account pays, call the helper with false and submit the signed authorization in the relayer’s `Tx.AuthorizationList`. If the authorization or outer transaction fails, check the actual delegation code and nonce before retrying.

The [simulated transaction tests](../wallet_typed_test.go) show a relayed delegation, a self-paid delegation, and nonce validation. A zero delegate clears the current delegation when the authorization is accepted.

## Submit an ERC-4337 operation

Create a bundler client with `userop.NewForChain` and call `SupportedEntryPoints` to verify the service supports the selected version. Use `EstimateGas` to fill the operation gas fields. Determine the smart account nonce and fill in the final fee values before hashing. For the v0.7 SimpleAccount, `userop.SignSimpleAccount` signs the digest with the owner wallet. For v0.8, `userop.Hash` computes the EIP-712 operation hash and the account’s validation contract determines how to sign it.

Submit with `Send` and query `Receipt` using the returned user-operation hash. The outer transaction may succeed while the operation itself fails. Check the operation receipt’s `Success` and `Reason` fields. [Bundler lifecycle test](../userop/userop_test.go) · [Operation hashing and signing test](../userop/hash_test.go)

## Sign a Permit2 allowance

First ensure the owner has approved the Permit2 contract on the token. Bind `tokens.Permit2(ownerWallet)` on supported presets or give the helper a verified deployment address. Call its `SignPermit` with the token, spender, base-unit amount, allowance expiration, and signature deadline. The wallet address supplies the owner. Pass the returned allowance and signature to a relayer, or submit them with the writer’s `Permit` method. [Permit2 signing test](../tokens/permit2_test.go)

**Next** · [Signers](signers.md)
