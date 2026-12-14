# Event streams and checkpoints

evmkit exposes raw logs through `Client.Events`, decoded ABI events through `contract.Events[T]`, and ERC-20 `Transfer` events through `token.Transfers`. All three use Go range-over-function iterators with a caller-supplied context.

## Choose a filter

For raw logs, pass a go-ethereum `FilterQuery` with contract addresses and indexed topic filters. Topic positions are ANDed. Multiple hashes in the same position are OR alternatives. A nil topic position matches any value. Only indexed event arguments participate in server-side topic filtering.

For ERC-20 transfers, `tokens.TransferFilter` accepts `From` and `To` address lists. Leaving both empty retrieves all matching transfers from the token contract.

## Backfill a block range

`Between(from, to)` includes both endpoints. An `AtBlock` reference sets a fixed upper bound. `Latest` resolves to the current head when traversal begins. Capture a fixed height if you need a repeatable export.

evmkit pages log queries, reduces the range when a provider reports too many results, and yields logs in block and log-index order.

<!-- go:check (ctx context.Context, token *tokens.ERC20Reader, recipient common.Address, fromBlock, toBlock uint64) error -->
```go
stream := token.Transfers(ctx, tokens.TransferFilter{
	To: []common.Address{recipient},
})

for transfer, err := range stream.Between(fromBlock, evmkit.AtBlock(toBlock)) {
	if err != nil {
		return err
	}

	fmt.Println(transfer.Raw.BlockNumber, transfer.Value)
}

return nil
```

`transfer.Value` is in raw token units. Use the token reader to format it for display. [Runnable event history](examples/events/main.go)

## Follow live events

`Watch()` starts after the head observed when watching begins. `From(height).Watch()` backfills from an inclusive height before following the chain. WebSocket heads can wake the watcher sooner. It reads logs through the RPC pipeline and can poll when subscriptions are unavailable.

The live watcher uses the configured confirmation count. One confirmation includes the event’s own block. Historical `Between` scans the requested blocks directly, so choose the upper bound when backfilling confirmed data. Break from the loop or cancel its context to stop watching.

## Save a checkpoint

Persist the cursor after processing an event. It includes the block number, block hash, and log index. On restart, use `stream.Resume(cursor).Watch()`. The watcher skips earlier or matching positions in that specific block hash. If the hash changed, it yields matching logs from the replacement block.

Save irreversible application effects and their cursor in the same database transaction where possible. The chain ID, block hash, and log index form a useful deduplication key. If a side effect cannot share the transaction, make it idempotent so a restart can replay safely.

## Handle reorganizations

Confirmations reduce exposure to reorganizations. Use a finalized boundary if your downstream action requires stronger settlement and the network supports it.

Call `Unconfirmed().Watch()` when you need near-head events and can reverse provisional effects. The watcher can emit a previously observed log again with `Removed()` set when its block is replaced. Reorg tracking is limited to its recent in-memory window. Persist enough state to reconcile deeper changes or changes seen while the process was offline.

## Build a resumable transfer indexer

The [transfer indexer](examples/indexer/indexer.go) backfills a fixed range, verifies saved block hashes, and switches to `Resume(cursor).Watch()`. The store commits each transfer and its cursor together. A repeated event with the same cursor leaves the projection unchanged. A removal drops the earlier provisional transfer. On restart, the indexer verifies the saved blocks and rewinds from the first mismatch before replaying.

Use one worker for each filter and checkpoint. A production store should scope records by chain, token, and filter. Keep provisional balances separate from any irreversible actions, and settle those actions at your application's chosen confirmation depth. [Reorg and restart test](examples/indexer/indexer_test.go)

For providers with strict limits, keep each initial block range within the provider’s documented bounds and split large address sets into separately checkpointed streams. Back off on quota errors. Historical backfills can run against an archive endpoint independently of a live subscription endpoint.

**Next** · [Testing](testing.md)
