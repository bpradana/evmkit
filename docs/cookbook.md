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

Run commands and expected inputs are listed in the [examples index](examples/README.md).
