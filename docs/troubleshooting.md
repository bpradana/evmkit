# Troubleshooting

- [The transaction is stuck](#the-transaction-is-stuck)
- [A crash left a nonce gap](#a-crash-left-a-nonce-gap)
- [A provider returns 429](#a-provider-returns-429)
- [A revert has no reason](#a-revert-has-no-reason)
- [Gas estimation reverts](#gas-estimation-reverts)
- [The RPC reports the wrong chain ID](#the-rpc-reports-the-wrong-chain-id)
- [The WebSocket keeps disconnecting](#the-websocket-keeps-disconnecting)
- [The client is closed](#the-client-is-closed)

## The transaction is stuck

Start with the signed hash and the sender’s nonce. If the transaction is pending, compare its fees with current network fees before calling `SpeedUp`. Keep tracking the original payment ID through the replacement. If the nonce has already been consumed, inspect the winning receipt or call `Resolve` before starting another payment. [Replacement behavior](transactions.md)

## A crash left a nonce gap

Restore the journal and bring up one sender worker first. Recover each open operation from its saved key. With the default local allocator, `Wallet.Repair` resends saved transactions and can fill an actual gap with a self-transfer that costs gas. Investigate gaps before running repair when another process may have submitted transactions from the same account. With a custom nonce manager, reconcile its reservations and the journal using the manager’s own recovery process. [Durable journals](journals.md)

## A provider returns 429

Check quotas and request volume per endpoint. Use bounded retries with backoff for reads, reduce event-query ranges, group compatible contract reads with Multicall3, or configure another verified provider. For a write with an uncertain outcome, preserve the signed hash and recover the original operation by key. [Provider configuration](configuration.md)

## A revert has no reason

Inspect `RevertError.Data` and `Selector`. Register the contract ABI for custom errors, using the implementation ABI when calling a proxy. A provider may omit revert data, or the contract may return an empty payload. For a mined transaction, `evmkit tx HASH --trace` can show the failing frame when the endpoint supports `debug_traceTransaction`. For preflight failures, use a call or a provider-supported `debug_traceCall` with the same inputs. [CLI transaction inspection](cli.md)

## Gas estimation reverts

An `ErrReverted` from `Client.EstimateGas` means the simulated call failed. The wallet can also fail during its separate preflight simulation. If submission failed and the pending handle has a zero hash, the wallet did not produce signed bytes for that attempt.

1. Reproduce the call with the same sender, destination, calldata, and value. For a token write, check balance, allowance, role, pause state, and deadlines as applicable.
2. Compare pending and latest state if the write depends on an approval or deposit that was just submitted. An endpoint may estimate using a view that does not include the dependency.
3. Inspect `RevertError` with `errors.As`. Decode the reason or selector before changing gas settings. A higher gas limit only addresses a gas-limit problem. Contract conditions still need to pass.
4. Retry after correcting the inputs or confirming the dependency. Reconcile a previously signed attempt separately if the operation already has a hash.

<!-- go:check (ctx context.Context, client *evmkit.Client, msg evmkit.Call) error -->
```go
gas, err := client.EstimateGas(ctx, msg)
var revert *evmkit.RevertError

if errors.As(err, &revert) {
	return fmt.Errorf("estimate reverted (selector 0x%x, reason %q): %w",
		revert.Selector, revert.Reason, err,
	)
}

if err != nil {
	return err
}

fmt.Println(gas)
return nil
```

## The RPC reports the wrong chain ID

`ErrWrongChain` can indicate an RPC endpoint on a different network or a prepared transaction intended for another chain. For a connection failure, compare the client’s effective expected ID with `eth_chainId` on each configured endpoint, including failovers. IDs in the RPC response are hexadecimal, for example `0x2105` is Base mainnet (8453).

```sh
curl -fsS "$EVM_RPC" \
  -H 'Content-Type: application/json' \
  --data '{"jsonrpc":"2.0","method":"eth_chainId","params":[],"id":1}'
```

Replace the incorrect endpoint or deliberately select the intended chain preset. Check environment configuration when it overrides an expected setting. For a prepared transaction, compare its chain ID with `client.ChainID()` and confirm the deployment address on that network before preparing a replacement. [Chain presets and provider checks](chains.md) · [Configuration](configuration.md)

## The WebSocket keeps disconnecting

Event watches use WebSocket `newHeads` to wake the reader early. Logs still come through the RPC pipeline. A disconnected head subscription falls back to polling, and the watcher retries the subscription. This can raise latency or HTTP request volume while the watch continues.

- Verify that `EVM_WS` or `WithWebSocket` points to a `ws://` or `wss://` URL for the same chain as the HTTP RPC list. Check authentication, provider subscription limits, and proxy idle timeouts.
- If the endpoint cannot sustain subscriptions, keep a healthy HTTP RPC endpoint configured and run with polling by removing the explicit WebSocket configuration and any WebSocket RPC URLs.
- Persist the cursor after processing each event. If your process or watch context ends, start a new watch with `Resume(cursor).Watch()` and deduplicate events when replay is possible.

Applications using the lower-level go-ethereum subscription API should handle the subscription error and reconnect or backfill. The polling behavior above describes evmkit’s event watcher. [Event streams and checkpoints](events.md)

## The client is closed

`Client.Close()` closes owned connections and cancels active work. New operations on that client return `ErrClosed`. This often happens when a constructor defers closing a client it returns to the caller, or when one worker closes a shared client while other workers still use it.

Move cleanup to the owner of the client. On shutdown, stop accepting work and let workers persist pending payment IDs and event cursors before closing the client. To resume service, dial a new client, recreate wallets and watchers, and reuse the durable journal. If a send or wait was interrupted during shutdown, recover by the original payment ID and reconcile its signed hash before attempting a new payment. [ErrClosed](errors.md#errclosed) · [Production checklist](production.md)

**Next** · [Error reference](errors.md)
