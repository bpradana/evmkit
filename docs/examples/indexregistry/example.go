package indexregistry

import (
	"context"
	"database/sql"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/contract"
	"github.com/bpradana/evmkit/indexer"
	"github.com/ethereum/go-ethereum/common"
)

// RegistryIndexer indexes registration and revocation into the application's
// registrations table (hash is a primary key). This example uses PostgreSQL.
func RegistryIndexer(client *evmkit.Client, db *sql.DB, name string, address common.Address, first uint64) (*indexer.Indexer[*sql.Tx], error) {
	idx, err := indexer.New(client, db, indexer.Config{
		Name: name,
	})
	if err != nil {
		return nil, err
	}

	err = idx.Register(Index(address, first,
		OnHashRegistered(func(ctx context.Context, tx *sql.Tx, event contract.Event[HashRegisteredEvent]) error {
			_, err := tx.ExecContext(ctx, "INSERT INTO registrations (hash, block_number) VALUES ($1,$2)",
				common.Hash(event.Value.Hash).Hex(), event.Raw.BlockNumber)

			return err
		}),
		OnHashRevoked(func(ctx context.Context, tx *sql.Tx, event contract.Event[HashRevokedEvent]) error {
			_, err := tx.ExecContext(ctx, "DELETE FROM registrations WHERE hash=$1", common.Hash(event.Value.Hash).Hex())

			return err
		}),
	))

	return idx, err
}

// FactoryIndexer indexes registries created by a factory whose HashRegistered
// event encodes the deployed address in the last 20 bytes. Application DDL
// gives factory_registrations a primary key on (block_hash, log_index).
func FactoryIndexer(client *evmkit.Client, db *sql.DB, name string, address common.Address, first uint64) (*indexer.Indexer[*sql.Tx], error) {
	idx, err := indexer.New(client, db, indexer.Config{
		Name:     name,
		Finality: indexer.Optimistic(32),
	})
	if err != nil {
		return nil, err
	}

	registration := OnHashRegistered(func(ctx context.Context, tx *sql.Tx, event contract.Event[HashRegisteredEvent]) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO factory_registrations (contract,hash,block_hash,log_index) VALUES ($1,$2,$3,$4)",
			event.Raw.Address.Hex(), common.Hash(event.Value.Hash).Hex(), event.Raw.BlockHash.Hex(), event.Raw.Index)

		return err
	})
	rollback := RollbackHashRegistered(registration, func(ctx context.Context, tx *sql.Tx, event contract.Event[HashRegisteredEvent]) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM factory_registrations WHERE block_hash=$1 AND log_index=$2",
			event.Raw.BlockHash.Hex(), event.Raw.Index)

		return err
	})

	err = idx.Register(DiscoverHashRegistered(Index[*sql.Tx](address, first), func(event contract.Event[HashRegisteredEvent]) (common.Address, error) {
		return common.BytesToAddress(event.Value.Hash[:]), nil
	}, rollback))

	return idx, err
}
