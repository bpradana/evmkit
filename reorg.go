package evmkit

import (
	"context"
	"errors"
	"math/big"
	"slices"
	"time"

	ethereum "github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	gethrpc "github.com/ethereum/go-ethereum/rpc"
)

func (p *Pending) externalReplacement(ctx context.Context, o waitOptions, candidates []Entry) (*Receipt, error) {
	c := p.w.c

	blockTag := "latest"

	switch {
	case o.finalized:
		blockTag = "finalized"
	case o.confirmations > 1:
		head, err := c.BlockNumber(ctx)
		if err != nil || head < o.confirmations-1 {
			return nil, nil
		}

		blockTag = hexutil.EncodeUint64(head - (o.confirmations - 1))
	}

	var confirmedNonce hexutil.Uint64
	if err := c.RPC().CallContext(ctx, &confirmedNonce, "eth_getTransactionCount", p.entry.From, blockTag); err != nil || uint64(confirmedNonce) <= p.entry.Nonce {
		return nil, nil
	}

	// A known attempt might have landed between the receipt poll and the nonce
	// query. Retry polling in that case or if the receipt lookup is inconclusive.
	for _, candidate := range candidates {
		if _, err := c.Receipt(ctx, candidate.Hash); !errors.Is(err, ErrNotFound) {
			return nil, nil
		}
	}

	head, err := c.BlockNumber(ctx)
	if err != nil {
		return nil, replacementFromNonce(ctx, c, p.entry, blockTag)
	}

	scheme := types.LatestSignerForChainID(new(big.Int).SetUint64(c.ChainID()))
	for depth := uint64(0); depth <= head && depth < 128; depth++ {
		block, err := c.Block(ctx, AtBlock(head-depth))
		if err != nil {
			break
		}

		for _, tx := range block.Transactions() {
			if tx.Nonce() != p.entry.Nonce {
				continue
			}

			from, err := types.Sender(scheme, tx)
			if err != nil || from != p.entry.From {
				continue
			}

			if slices.ContainsFunc(candidates, func(e Entry) bool {
				return e.Hash == tx.Hash()
			}) {
				return nil, nil
			}

			r, err := c.Receipt(ctx, tx.Hash())
			if err != nil || r.BlockNumber == nil || r.TxHash != tx.Hash() {
				break
			}

			confirmed, err := c.confirmed(ctx, r, o)
			if err != nil || !confirmed {
				// The canonical chain may have changed during the scan.
				return nil, nil
			}

			result := &Receipt{
				Receipt: r,
			}
			if r.Status == types.ReceiptStatusFailed {
				return result, errors.Join(ErrReplaced, p.minedRevert(ctx, tx, r))
			}

			return result, ErrReplaced
		}
	}

	return nil, replacementFromNonce(ctx, c, p.entry, blockTag)
}

// Recheck a moving block reference after a scan that could not identify the winner.
func replacementFromNonce(ctx context.Context, c *Client, entry Entry, blockTag string) error {
	if ctx.Err() != nil {
		return nil
	}

	if blockTag != "finalized" {
		var nonce hexutil.Uint64
		if err := c.RPC().CallContext(ctx, &nonce, "eth_getTransactionCount", entry.From, blockTag); err != nil || uint64(nonce) <= entry.Nonce {
			return nil
		}
	}

	return ErrReplaced
}

func (p *Pending) monitorReceipt(r *types.Receipt, tx *types.Transaction) {
	c := p.w.c
	if c.hooks.OnReorg == nil {
		return
	}

	ctx, done, err := c.activity(c.life)
	if err != nil {
		return
	}

	go func() {
		defer done()

		interval := max(time.Second, c.chain.BlockTime)
		for pause(ctx, interval) == nil {
			canonical, err := c.header(ctx, r.BlockNumber)
			if errors.Is(err, ethereum.NotFound) || err == nil && canonical.Hash() != r.BlockHash {
				c.hooks.OnReorg(TxInfo{
					tx,
					true,
					r.TxHash,
				})

				entries, err := p.candidates(ctx)
				if err == nil {
					active, decodeErr := p.w.fromEntry(entries[len(entries)-1])
					if decodeErr == nil {
						_ = p.w.broadcast(ctx, active, false)
					}
				}

				return
			}

			if err != nil {
				continue
			}

			finalized, err := c.header(ctx, big.NewInt(int64(gethrpc.FinalizedBlockNumber)))
			if err == nil && finalized.Number.Cmp(r.BlockNumber) >= 0 {
				if entries, err := p.candidates(ctx); err == nil {
					p.settle(ctx, entries, tx.Hash())
				}

				return
			}
		}
	}()
}
