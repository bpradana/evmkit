package indexer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/bpradana/evmkit"
	ethereum "github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

type storedBlock struct {
	checkpoint Checkpoint
	parent     common.Hash
	logs       []types.Log
}

func (i *Indexer[T]) storedBlock(ctx context.Context, name string, number uint64) (storedBlock, error) {
	var result storedBlock

	err := i.transact(ctx, func(_ T, q Queries) error {
		var hash, parent, logs []byte

		err := q.QueryRow(ctx, `SELECT block_hash, parent_hash, logs FROM evmkit_indexer_blocks WHERE name=$1 AND block_number=$2`,
			name, int64(number)).Scan(&hash, &parent, &logs)
		if err != nil {
			return err
		}

		if len(hash) != common.HashLength || len(parent) != common.HashLength {
			return ErrIncompatible
		}

		result.checkpoint.Number = number
		result.checkpoint.Hash = common.BytesToHash(hash)
		result.parent = common.BytesToHash(parent)

		return json.Unmarshal(logs, &result.logs)
	})

	return result, err
}

func (i *Indexer[T]) rewind(ctx context.Context, owner string, checkpoint *Checkpoint) (*Checkpoint, error) {
	current := *checkpoint

	// Find and verify the ancestor before committing any inverse operations.
	for checked := uint64(0); checked < i.cfg.Finality.depth; checked++ {
		block, err := i.storedBlock(ctx, i.cfg.Name, current.Number)
		if err != nil || block.checkpoint.Hash != current.Hash || current.Number == 0 {
			return nil, errors.Join(ErrRetention, err)
		}

		current.Number--
		current.Hash = block.parent

		ancestor, err := i.header(ctx, current.Number)
		if errors.Is(err, ethereum.NotFound) || errors.Is(err, evmkit.ErrNotFound) {
			continue
		}

		if err != nil {
			return nil, err
		}

		if ancestor.Hash() != current.Hash {
			continue
		}

		if err := i.rollbackTo(ctx, owner, *checkpoint, current); err != nil {
			return nil, err
		}

		return &current, nil
	}

	return nil, ErrRetention
}

func (i *Indexer[T]) rollbackTo(ctx context.Context, owner string, tip, target Checkpoint) error {
	for tip.Number > target.Number {
		block, err := i.storedBlock(ctx, i.cfg.Name, tip.Number)
		if err != nil {
			return err
		}

		var callbackCompleted bool

		started := time.Now()

		err = i.transact(ctx, func(tx T, q Queries) error {
			if err := i.lockCheckpoint(ctx, q, owner, &tip); err != nil {
				return err
			}

			sources := i.sources
			if i.hasDiscovery() {
				records, err := i.loadDiscoveries(ctx, q)
				if err != nil {
					return err
				}

				dynamic, err := i.deployments(records)
				if err != nil {
					return err
				}

				sources = append(slices.Clone(sources), dynamic...)
			}

			for j := len(block.logs) - 1; j >= 0; j-- {
				log := block.logs[j]
				for _, source := range sources {
					if source.deployment.Address != log.Address || source.deployment.StartBlock > log.BlockNumber {
						continue
					}

					for h := len(source.handlers) - 1; h >= 0; h-- {
						handler := source.handlers[h]
						if !handler.matches(log.Topics) {
							continue
						}

						if err := handler.rollback(ctx, tx, log); err != nil {
							return &ProcessingError{
								Name:      i.cfg.Name,
								Signature: handler.signature,
								Log:       log,
								Handler:   h,
								Cause:     err,
							}
						}
					}
				}
			}

			if i.hasDiscovery() {
				if err := q.Exec(ctx, `DELETE FROM evmkit_indexer_discoveries WHERE name=$1 AND start_block=$2`, i.cfg.Name, int64(tip.Number)); err != nil {
					return err
				}
			}

			if err := q.Exec(ctx, `DELETE FROM evmkit_indexer_blocks WHERE name=$1 AND block_number=$2`, i.cfg.Name, int64(tip.Number)); err != nil {
				return err
			}

			err := q.Exec(ctx, `UPDATE evmkit_indexer_checkpoints SET block_number=$2, block_hash=$3, updated_at=clock_timestamp(),
				lease_until=clock_timestamp() + $4 * interval '1 millisecond' WHERE name=$1`,
				i.cfg.Name, int64(tip.Number-1), block.parent[:], i.cfg.LeaseDuration.Milliseconds())
			callbackCompleted = err == nil

			return err
		})
		if err != nil && callbackCompleted {
			err = i.reconcileCheckpoint(ctx, tip.Number-1, block.parent, err)
		}

		i.observe("rollback", started, len(block.logs), err)

		if err != nil {
			return fmt.Errorf("indexer: rewind block %d: %w", tip.Number, err)
		}

		tip.Number--
		tip.Hash = block.parent
	}

	return nil
}
