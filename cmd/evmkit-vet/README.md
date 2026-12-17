# evmkit-vet

`evmkit-vet` is a Go vet tool for evmkit applications. Run it before merging
payment and contract changes to catch discarded transaction handles, unkeyed
sends, unsafe wait contexts, and other mistakes visible in Go source.

[Analyzer and flag reference](../../docs/cli-reference.md#evmkit-vet)

## Install and run

Use Go 1.26 or newer. Put the Go binary directory on your `PATH`, then run
the checks from your application module.

```sh
go install github.com/bpradana/evmkit/cmd/evmkit-vet@latest
evmkit-vet help
go vet -vettool="$(command -v evmkit-vet)" ./...
```

Each diagnostic identifies a source file and line. To focus on one check while
fixing a report, enable that analyzer by name.

```sh
go vet -vettool="$(command -v evmkit-vet)" -unusedpending ./...
evmkit-vet help settlement
```

All analyzers run by default. The settlement check has a separate option
that requires an explicit wait policy.

```sh
go vet -vettool="$(command -v evmkit-vet)" -settlement.require-wait-policy ./...
```

## Checks and fixes

| Analyzer | What it detects | How to respond |
| --- | --- | --- |
| `badaddress` | An invalid constant passed to `evmkit.MustAddress` | Correct the constant. For user input, use `ParseAddress` and handle the error. |
| `hardcodedkey` | A private-key-shaped constant passed to `evmkit.PrivateKey` | Load the key through your secret configuration or use a managed signer. |
| `unusedpending` | A pending result that is explicitly discarded | Retain the handle or record the signed hash and operation ID for reconciliation. |
| `sendwithoutkey` | A direct unkeyed send inside a loop | Pass a stable key per logical operation and reuse it across retries. |
| `nocontext` | A direct unkeyed send or a wait using `context.Background()` in an HTTP handler | Use the operation’s stored key and a request context or bounded child context. |
| `floatingamount` | A direct float-to-integer conversion used to initialize a `big.Int` | Parse decimal text in the asset’s smallest units with `units.Parse`. |
| `settlement` | With the option enabled, a direct wait that relies on the client’s default confirmation policy | Pass `Confirmations(n)` or `UntilFinalized()` according to the application’s policy. |
| `multiline` | Single-line struct fields and nonempty blocks covered by the formatting rule | Give fields and statements their own lines, then run `gofmt`. |

## Keep the submission handle

Persist the payment ID before the first attempt and pass it to the wallet.
Return the pending handle even when submission returns an error, so the caller
can reconcile an uncertain outcome.

<!-- go:check (ctx context.Context, wallet *evmkit.Wallet, tx evmkit.Tx, paymentID string) (*evmkit.Pending, error) -->
```go
pending, err := wallet.Send(ctx, tx, evmkit.Key(paymentID))
if err != nil {
    return pending, fmt.Errorf("submit payment %s: %w", paymentID, err)
}
return pending, nil
```

Wait with a deadline appropriate to the workflow. Two confirmations count the
block containing the transaction and one descendant.

<!-- go:check (ctx context.Context, pending *evmkit.Pending) (*evmkit.Receipt, error) -->
```go
waitCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
defer cancel()
return pending.Wait(waitCtx, evmkit.Confirmations(2))
```

If the wait expires, resume from the original ID and signed hash. The timeout
can occur after submission or inclusion. [Transaction recovery](../../docs/recovery.md)

## Add it to CI

Install the tool in the CI job and invoke it with `go vet -vettool`. Run
`go vet ./...` separately if your job also needs the standard Go analyzers.
Use the explicit settlement flag when your project requires every payment
wait to name its policy. The checks inspect local Go syntax and types, so
wrappers and dynamically supplied options may need separate tests.

[CLI guide](../../docs/cli.md#check-transaction-handling-with-evmkit-vet)
