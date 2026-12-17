# signer

Attach an Ethereum signing account to an evmkit client. Use this module to
load an encrypted keyfile, derive an account from a mnemonic, load a hex key
from secret configuration, or adapt a remote secp256k1 signing service.

[Signing guide](../docs/signers.md) · [Go API](https://pkg.go.dev/github.com/bpradana/evmkit/signer)

## Install and choose a signer

Use Go 1.26 or newer. Add the signer module from your application.

```sh
go get github.com/bpradana/evmkit/signer@latest
```

| Key source | Constructor | Inputs |
| --- | --- | --- |
| Ethereum V3 JSON keystore | `signer.Keystore(path, password)` | An encrypted keyfile and its password |
| English BIP-39 mnemonic | `signer.Mnemonic(phrase, passphrase, account, index)` | Phrase, optional BIP-39 passphrase, and derivation indices |
| Hex private key | `signer.FromHex(key)` | A secp256k1 private key provided by your secret configuration |
| KMS or HSM | `signer.Remote(address, signDigest)` | The expected Ethereum address and a callback for signing an existing digest |
| Local tests | `evmtest.Chain.Account(name)` | A funded account on the simulated chain, from the SDK test helpers |

## Open a keystore or derive an account

Read the password from your secret configuration and pass the expected
address from your application settings. Checking the address before giving
the signer to a wallet helps catch a keyfile mix-up. Construct the client
with the expected chain separately.

<!-- go:check (client *evmkit.Client, keystorePath, password string, expected common.Address) (*evmkit.Wallet, error) -->
```go
key, err := signer.Keystore(keystorePath, password)
if err != nil {
    return nil, err
}
if key.Address() != expected {
    return nil, fmt.Errorf("keystore address %s does not match %s", key.Address(), expected)
}
return client.WithSigner(key), nil
```

For a mnemonic, the two indices select the account and address in
`m/44'/60'/account'/0/index`. Confirm the passphrase and both indices against
the address expected by the existing wallet before sending.

<!-- go:check (client *evmkit.Client, phrase, passphrase string, account, index uint32) (*evmkit.Wallet, error) -->
```go
key, err := signer.Mnemonic(phrase, passphrase, account, index)
if err != nil {
    return nil, err
}
return client.WithSigner(key), nil
```

## Connect a remote secp256k1 signer

Derive the configured Ethereum address from the managed key’s public key.
Implement `signer.DigestFunc` using your provider’s prehashed signing API.
The callback receives a 32-byte Keccak digest as a `common.Hash` and returns
an ASN.1 DER ECDSA signature or a 65-byte recoverable signature. Submit the
digest directly to the provider. The adapter normalizes the signature and
checks that the recovered address matches the configured address.

<!-- go:check (client *evmkit.Client, address common.Address, signDigest signer.DigestFunc) *evmkit.Wallet -->
```go
return client.WithSigner(signer.Remote(address, signDigest))
```

Respect the callback context and return provider failures to the wallet.
Enforce transaction policy and key permissions at the appropriate service
boundary. The digest callback cannot infer the transaction recipient or
value from the hash alone. [KMS and HSM integration examples](../docs/signers.md#integrate-a-remote-signer)

## Sign a message or transaction

For an EIP-191 personal message, pass the message bytes to the wallet.

<!-- go:check (ctx context.Context, wallet *evmkit.Wallet, message []byte) ([]byte, error) -->
```go
return wallet.SignMessage(ctx, message)
```

Use `SignTypedData` for EIP-712 structured data. Review the domain, chain,
contract, expiry, and nonce for authorizations such as permits. For on-chain
writes, use the wallet’s transaction API so evmkit can simulate the call,
allocate the nonce, and prepare the signed attempt. [Transactions](../docs/transactions.md)

## Diagnose setup failures

- A keystore decryption failure calls for checking the file format and the
  password supplied by your secret configuration.
- A surprising mnemonic address calls for comparing the derivation path,
  indices, and passphrase with the original wallet.
- A remote signature that fails recovery calls for checking the managed key,
  curve, signature encoding, and whether the provider hashed the digest again.

Keep key material, passwords, and raw signing requests out of logs. Use a
disposable testnet account or a simulated account while testing integration.
