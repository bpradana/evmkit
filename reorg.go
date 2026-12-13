package evmkit

import (
	"context"
	"errors"
	"math/big"
	"time"

	ethereum "github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	gethrpc "github.com/ethereum/go-ethereum/rpc"
)

func (p *Pending) externalReplacement(ctx context.Context, o waitOptions) (*Receipt, Entry, error) {
	c := p.w.c

	var confirmedNonce hexutil.Uint64
	if err := c.RPC().CallContext(ctx, &confirmedNonce, "eth_getTransactionCount", p.entry.From, "latest"); err != nil || uint64(confirmedNonce) <= p.entry.Nonce {
		return nil, Entry{}, nil
	}

	head, err := c.BlockNumber(ctx)
	if err != nil {
		return nil, Entry{}, nil
	}

	scheme := types.LatestSignerForChainID(new(big.Int).SetUint64(c.ChainID()))
	for depth := uint64(0); depth <= head && depth < 128; depth++ {
		block, err := c.Block(ctx, AtBlock(head-depth))
		if err != nil {
			return nil, Entry{}, nil
		}

		for _, tx := range block.Transactions() {
			if tx.Nonce() != p.entry.Nonce || tx.Hash() == p.entry.Hash {
				continue
			}

			from, err := types.Sender(scheme, tx)
			if err != nil || from != p.entry.From {
				continue
			}

			r, err := c.Receipt(ctx, tx.Hash())
			if err != nil || r.BlockNumber == nil {
				return nil, Entry{}, nil
			}

			confirmed, err := c.confirmed(ctx, r, o)
			if err != nil || !confirmed {
				return nil, Entry{}, nil
			}

			result := &Receipt{
				Receipt: r,
			}
			if r.Status == types.ReceiptStatusFailed {
				return result, Entry{}, errors.Join(ErrReplaced, p.minedRevert(ctx, tx, r))
			}

			return result, Entry{}, ErrReplaced
		}
	}

	return nil, Entry{}, nil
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
