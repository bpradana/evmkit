# A payment service in 15 minutes

Create an idempotent payment worker with PostgreSQL and a recovery test.
The project uses Anvil and disposable development keys for the first run.

## Create the project

Install Go 1.26 or later, Docker Compose, and Foundry. Then install the CLI.

```sh
go install github.com/bpradana/evmkit/cmd/evmkit@v1.1.0
evmkit init --template payments --module example.com/payments --dir payments
cd payments
go mod tidy
go test ./...
docker compose up -d --wait
```

The test uses an in-process EVM. It submits a payment, drops the RPC reply
after acceptance, and recovers the signed attempt from the error.

## Submit locally

Run `anvil` in a separate terminal. Export the addresses and signing key
from Anvil's disposable test accounts. Keep private keys out of shell history
and source control.

```sh
cp .env.example .env
# Fill in PRIVATE_KEY for one local account and PAYMENT_TO for another.
set -a
. ./.env
set +a
go run . --migrate-only
evmkit doctor "$EVM_RPC" --store "$DATABASE_URL"
go run .
```

The worker uses `PAYMENT_KEY` as its business identifier. It prints the
confirmed transaction hash. Run it again with the same key and payload
to recover the same payment. Persist the key with the invoice before
the first send. Use a different key for an independent payment.

## Diagnose and recover

Use `evmkit.Uncertain(err)` for a lost broadcast response or unknown
store commit. A submission error retains the original pending handle, so
`errors.As` can recover it even when your caller returned only the error.
`evmkit.Retryable(err)` identifies transient RPC failures and
`evmkit.UserFault(err)` identifies detectable caller-correctable errors.
See [recovery](recovery.md) for what to do with an uncertain outcome.

To inspect the sender and preview gap repair, supply the public sender
address from Anvil.

```sh
export EVM_JOURNAL="$DATABASE_URL"
evmkit journal ls --chain-id 31337 --from "$SENDER_ADDRESS" --state pending --plan
```

The plan shows unfinished attempts, the provider's pending nonce, and
specific gaps. `journal repair` previews by default. Follow the
[repair procedure](cli.md#inspect-or-repair-a-transaction-store) before
authorizing a mutation.

For the same starter with typed event projection and checkpoints, use
`evmkit init --template indexer --module example.com/indexer --dir indexer`.
Run its `--migrate-only` command first, set `TOKEN_ADDRESS` and `START_BLOCK`,
and run it with `--once` to backfill or without that flag to follow new blocks.

## Deploy the worker

Set a production chain explicitly in the worker and use dedicated
credentials for PostgreSQL and the signer. Keep strict keys enabled and
share one durable journal across replicas for the same signer. Use
[production checks](production.md) before enabling submissions.
