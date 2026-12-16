package indexer

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

type discovered struct {
	Address    common.Address
	Factory    int
	Rule       int
	StartBlock uint64
	BlockHash  common.Hash
	LogIndex   uint
}

func (i *Indexer[T]) hasDiscovery() bool {
	for _, source := range i.sources {
		if len(source.discoveries) != 0 {
			return true
		}
	}

	return false
}

func (i *Indexer[T]) loadDiscoveries(ctx context.Context, q Queries) ([]discovered, error) {
	var raw []byte

	query := `SELECT COALESCE(json_agg(json_build_object(
		'Address', '0x' || encode(address, 'hex'), 'Factory', factory, 'Rule', rule,
		'StartBlock', start_block, 'BlockHash', '0x' || encode(block_hash, 'hex'),
		'LogIndex', log_index)), '[]'::json)
		FROM evmkit_indexer_discoveries WHERE name=$1`
	if i.cfg.Dialect == MySQL {
		query = `SELECT COALESCE(JSON_ARRAYAGG(JSON_OBJECT(
			'Address', CONCAT('0x', HEX(address)), 'Factory', factory, 'Rule', rule,
			'StartBlock', start_block, 'BlockHash', CONCAT('0x', HEX(block_hash)),
			'LogIndex', log_index)), JSON_ARRAY())
			FROM evmkit_indexer_discoveries WHERE name=$1`
	}

	err := q.QueryRow(ctx, query, i.cfg.Name).Scan(&raw)
	if err != nil {
		return nil, err
	}

	var records []discovered

	if err := json.Unmarshal(raw, &records); err != nil {
		return nil, err
	}

	slices.SortFunc(records, func(a, b discovered) int {
		if n := cmp.Compare(a.StartBlock, b.StartBlock); n != 0 {
			return n
		}

		return cmp.Compare(a.LogIndex, b.LogIndex)
	})

	return records, nil
}

func (i *Indexer[T]) deployments(records []discovered) ([]Source[T], error) {
	sources := make([]Source[T], 0, len(records))
	for _, record := range records {
		if record.Factory < 0 || record.Factory >= len(i.sources) || record.Rule < 0 ||
			record.Rule >= len(i.sources[record.Factory].discoveries) {
			return nil, ErrIncompatible
		}

		sources = append(sources, Contract(Deployment{
			Address:    record.Address,
			StartBlock: record.StartBlock,
		}, i.sources[record.Factory].discoveries[record.Rule].handlers...))
	}

	return sources, nil
}

func (i *Indexer[T]) discover(logs []types.Log, persisted []discovered) ([]discovered, error) {
	known := make(map[common.Address]discovered, len(persisted)+len(i.sources))
	for _, source := range i.sources {
		known[source.deployment.Address] = discovered{
			Factory: -1,
		}
	}

	for _, record := range persisted {
		known[record.Address] = record
	}

	var additions []discovered

	for _, log := range logs {
		for factory, source := range i.sources {
			if source.deployment.Address != log.Address || source.deployment.StartBlock > log.BlockNumber {
				continue
			}

			for ruleID, rule := range source.discoveries {
				if len(log.Topics) > 0 && log.Topics[0] == rule.match.topics[0][0] && len(log.Topics) != rule.match.topicCount {
					return nil, fmt.Errorf("%w: malformed factory log at block %d, index %d", ErrDecode, log.BlockNumber, log.Index)
				}

				if !rule.match.matches(log.Topics) {
					continue
				}

				address, err := rule.extract(log)
				if err != nil {
					return nil, fmt.Errorf("indexer: factory %s, block %d, log %d: %w", log.Address, log.BlockNumber, log.Index, err)
				}

				if address == (common.Address{}) {
					return nil, errors.New("indexer: factory returned a zero address")
				}

				if previous, ok := known[address]; ok {
					if previous.Factory != factory || previous.Rule != ruleID {
						return nil, fmt.Errorf("indexer: conflicting discovery for %s", address)
					}

					continue
				}

				record := discovered{
					Address:    address,
					Factory:    factory,
					Rule:       ruleID,
					StartBlock: log.BlockNumber,
					BlockHash:  log.BlockHash,
					LogIndex:   log.Index,
				}
				known[address] = record
				additions = append(additions, record)
			}
		}
	}

	return additions, nil
}

func (i *Indexer[T]) fetchWithDiscovery(ctx context.Context, h *types.Header, known []discovered) ([]types.Log, []Source[T], []discovered, error) {
	dynamic, err := i.deployments(known)
	if err != nil {
		return nil, nil, nil, err
	}

	sources := append(slices.Clone(i.sources), dynamic...)

	logs, err := i.fetch(ctx, h, sources)
	if err != nil {
		return nil, nil, nil, err
	}

	created, err := i.discover(logs, known)
	if err != nil {
		return nil, nil, nil, err
	}

	if len(created) == 0 {
		return logs, sources, nil, nil
	}

	newSources, err := i.deployments(created)
	if err != nil {
		return nil, nil, nil, err
	}

	sameBlock, err := i.fetch(ctx, h, newSources)
	if err != nil {
		return nil, nil, nil, err
	}

	logs, err = orderLogs(append(logs, sameBlock...))

	return logs, append(sources, newSources...), created, err
}
