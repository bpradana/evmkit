package indexer

import (
	"context"
	"fmt"

	"github.com/bpradana/evmkit"
	"github.com/ethereum/go-ethereum/common"
)

// Fetch numeric ranges only with an explicit finalized/safe policy and a
// provider trusted to return complete, consistent history. The default path
// queries by block hash so an empty answer is scoped to one fork.
func (i *Indexer[T]) fetchRange(ctx context.Context, from uint64, headers []fetchedBlock) (int, error) {
	count := 0
	to := from + uint64(len(headers)) - 1
	starts := make(map[common.Address]uint64, len(i.sources))

	for _, source := range i.sources {
		starts[source.deployment.Address] = source.deployment.StartBlock
	}

	for _, query := range logQueries(common.Hash{}, to, i.sources) {
		query.BlockHash = nil
		for wrapped, err := range i.client.Events(ctx, query).Between(from, evmkit.AtBlock(to)) {
			if err != nil {
				return count, fmt.Errorf("indexer: fetch range %d–%d: %w", from, to, err)
			}

			log := wrapped.Log

			start, ok := starts[log.Address]
			if !ok || log.BlockNumber < from || log.BlockNumber > to || log.Removed ||
				log.TxHash == (common.Hash{}) || !matchesQuery(query.Topics, log.Topics) {
				return count, fmt.Errorf("%w: invalid range result at block %d index %d", ErrCanonical, log.BlockNumber, log.Index)
			}

			block := &headers[log.BlockNumber-from]
			if block.err != nil {
				return count, block.err
			}

			if block.header.Hash() != log.BlockHash {
				return count, fmt.Errorf("%w: ranged log disagrees with header at %d", ErrCanonical, log.BlockNumber)
			}

			if log.BlockNumber >= start {
				count++
				if count > 100_000 {
					return count, ErrRangeDensity
				}

				block.logs = append(block.logs, log)
			}
		}
	}

	for n := range headers {
		var err error

		headers[n].logs, err = orderLogs(headers[n].logs)
		if err != nil {
			return count, err
		}
	}

	return count, nil
}

func nextRange(current, maximum, count int) int {
	switch {
	case count > 20_000:
		return max(1, current/2)
	case count < 2_000:
		return min(maximum, current*2)
	default:
		return current
	}
}
