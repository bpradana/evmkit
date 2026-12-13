# Signers and signing

An evmkit signer exposes an Ethereum address and signs transactions or digests. Attach it with `client.WithSigner(signer)`. The client’s chain ID is used when signing a transaction. Keeping the signing account and network explicit helps prevent cross-network sends.

## Choose a signer

| Source | API |
| --- | --- |
| Hex key loaded from your application’s secret configuration | `evmkit.PrivateKey` |
| Hex key passed through a process environment variable | `evmkit.PrivateKeyFromEnv` |
| Encrypted Ethereum JSON keyfile | `signer.Keystore` |
| English BIP-39 phrase and optional passphrase | `signer.Mnemonic` |
| Managed or remote secp256k1 key | `signer.Remote` or an implementation of `evmkit.Signer` |
| Local simulation | `evmtest.Chain.Account` |

`PrivateKeyFromEnv` unsets the specified variable in the current process after reading it. Load it once and reuse the returned signer. It remains the application’s responsibility to store and deliver key material securely. Keep keys, phrases, passwords, raw signing requests, and signed transactions out of routine logs.

The mnemonic signer derives Ethereum accounts using `m/44'/60'/account'/0/index`. Confirm both indexes when migrating an account. The credentials emitted by `evmtest` are deterministic test fixtures suitable only for simulation.

## Integrate a remote signer

`signer.Remote(address, digestFunc)` passes a 32-byte digest to the callback. Have the service sign the digest with secp256k1 and return the recoverable or DER signature expected by the adapter. Services that hash input as part of their signing operation require an explicit prehashed path. The adapter converts and validates signatures against the supplied Ethereum address.

Enforce key access and transaction policy in the signing service when those controls belong outside the application. Use `WithReadOnly` for clients that should reject signing and protected write calls, and `WithDryRun` for transaction preparation that exercises signing without broadcasting.

## Sign a message or typed data

`Wallet.SignMessage` signs an EIP-191 personal message. `Wallet.SignTypedData` uses EIP-712 typed data from go-ethereum. Both return a signature and do not create a transaction receipt. Review the typed-data domain, chain ID, verifying contract, expiry, and nonce before exposing a signature to a caller. For example, an ERC-20 permit signature can authorize a spender even though signing it requires no gas.

For compatibility with existing go-ethereum bindings, see [migration](migration.md). For transaction preparation and receipt handling, see [transactions](transactions.md).
