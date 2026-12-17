# Signers and signing

An evmkit signer exposes an Ethereum address and signs transactions or digests. Attach it with `client.WithSigner(signer)`. The client’s chain ID is used when signing a transaction. Keeping the signing account and network explicit helps prevent cross-network sends.

## Choose a signer

For keystores, mnemonics, or remote signatures, install the optional module
with `go get github.com/bpradana/evmkit/signer@latest`.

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

### AWS KMS

Create a signing key with key spec `ECC_SECG_P256K1` and usage `SIGN_VERIFY`. Fetch its public key once and derive the configured Ethereum address from the uncompressed secp256k1 point. In the `signer.Remote` callback, call AWS KMS `Sign` with the key ID, `Message: digest[:]`, `MessageType: DIGEST`, and `SigningAlgorithm: ECDSA_SHA_256`. Return the response’s DER signature. The message type tells KMS to sign the supplied 32-byte digest directly.

### Google Cloud KMS

Choose an `EC_SIGN_SECP256K1_SHA256` key version. Call `AsymmetricSign` with the version resource name and the existing digest in the 32-byte SHA-256 digest field. Use the service’s CRC32C fields to validate request and response integrity. Return the DER signature to `signer.Remote`. Derive and verify the Ethereum address from the key version’s public key.

### PKCS#11 HSM

Open a session using your HSM client and locate a secp256k1 signing key. In the digest callback, use `CKM_ECDSA` on the digest. For a fixed-width 64-byte result, split it into 32-byte `r` and `s` integers and DER-encode them before returning. Check the HSM's vendor documentation for the output shape and session concurrency guarantees.

The [remote signer tests](../signer/signer_test.go) verify DER parsing, recovery parity, and address matching without external credentials. Load encrypted keyfiles with `signer.Keystore(path, password)` and pass the returned signer to `client.WithSigner`. The [mnemonic tests](../signer/mnemonic_test.go) show deriving a configured account and address index.

## Sign a message or typed data

`Wallet.SignMessage` signs an EIP-191 personal message. `Wallet.SignTypedData` uses EIP-712 typed data from go-ethereum. Both return a signature and do not create a transaction receipt. Review the typed-data domain, chain ID, verifying contract, expiry, and nonce before exposing a signature to a caller. For example, an ERC-20 permit signature can authorize a spender even though signing it requires no gas.

For compatibility with existing go-ethereum bindings, see [migration](migration.md). For transaction preparation and receipt handling, see [transactions](transactions.md).

**Next** · [Account abstraction](account-abstraction.md)
