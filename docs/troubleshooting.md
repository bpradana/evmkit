# Troubleshooting

## The transaction is stuck

Look up the signed hash and compare its nonce with the sender’s pending nonce. If it is still pending, check current base fees before calling `SpeedUp`. Keep tracking the original payment ID. If the nonce has already been consumed, inspect the replacement result before submitting another payment.

## A crash left a nonce gap

Restore the journal and bring up one sender worker first. Recover each open operation from its saved key. With the default local allocator, `Wallet.Repair` resends saved transactions and can fill an actual gap with a self-transfer that costs gas. Investigate gaps before running repair when another process may have submitted transactions from the same account.

## A provider returns 429

Check quotas and the request volume per endpoint. Use bounded retries with backoff for reads. Reduce event query range sizes, use Multicall3 for groups of contract reads, and configure another verified provider.

## A revert has no reason

Inspect `RevertError.Data` and `Selector`. Register the contract ABI for custom errors. A provider may omit data, or the contract may revert with an empty payload. When the provider supports traces, use `evmkit tx HASH --trace` to inspect the call tree and failing frame.

**Next** · [Error reference](errors.md)
