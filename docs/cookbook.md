# Cookbook

Use these short recipes to choose a runnable example or a full guide.

| Recipe | Run or read |
| --- | --- |
| Read an account balance with its observed block height | [Balance example](examples/balance/main.go) |
| Resolve an address from a mainnet ENS name | [ENS example](examples/ens/main.go) |
| Display a token balance with the token’s own decimals | [ERC-20 example](examples/erc20/main.go) |
| Read several holder balances in one batch | [Multicall example](examples/multicall/main.go) |
| Backfill transfers across a fixed range | [Events example](examples/events/main.go) |
| Build a resumable event consumer | [Event checkpoints](events.md#save-a-checkpoint) |
| Preview a transaction without broadcasting | [Dry-run test](examples/dryrun/preview_test.go) |
| Deploy a contract and read from its receipt address | [Deployment test](examples/deployment/deployment_test.go) |
| Retry after losing a broadcast response | [Payment recovery test](examples/payments/payment_test.go) |
| Atomically save a signed payment with a business record | [SQL journal recipe](journals.md#commit-a-signed-payment-with-application-state) |
| Use a remote key | [Signer integration](signers.md#integrate-a-remote-signer) |
| Respect per-provider quotas | [RPC routing and middleware](configuration.md#websocket-and-middleware) |

| Send a local payment and wait | [README payment quick start](../README.md#send-a-payment-locally) |
| Keep a stable ID for a USDC payment | [Transaction identity](transactions.md#supply-the-amount-fees-and-payment-id) and [token transfer methods](contracts.md) |
| Batch balances for many holders | [Runnable batch client](examples/multicall/main.go) |
| Batch state from an NFT and a vault | [Typed calls](contracts.md) |
| Read a historical balance | [Read chain state](getting-started.md) and [block-selector tests](../client_test.go) |
| Bind a verified proxy at runtime | [Verified proxy test](../contract/verified_test.go) |
| Generate bindings for a deployed address | [Verified ABI CLI](cli.md#generate-bindings-for-a-verified-deployment) |
| Test a generated deployment | [Deployment test](examples/deployment/deployment_test.go) |
| Filter incoming transfers by recipient | [Event filters](events.md#choose-a-filter) |
| Roll back a provisional transfer | [Indexer test](examples/indexer/indexer_test.go) |
| Sign a gasless ERC-20 permit | [EIP-2612 signing test](../tokens/permit_test.go) |
| Authorize a relayed token spend through Permit2 | [Permit2 signing test](../tokens/permit2_test.go) |
| Delegate an externally owned account | [EIP-7702 transaction tests](../wallet_typed_test.go) |
| Sign an ERC-4337 SimpleAccount operation | [User-operation test](../userop/hash_test.go) |
| Add RPC tracing and metrics | [OpenTelemetry setup](advanced.md) |
| Reproduce an RPC failure offline | [Recorded batch test](../evmtest/replay_test.go) |
| Keep a gas baseline for a contract call | [Gas snapshot test](../evmtest/snapshot_test.go) |

Run commands and expected inputs are listed in the [examples index](examples/README.md).

**Next** · [Runnable examples](examples/README.md)
