package indextransfers

import (
	"context"
	"database/sql"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/contract"
	"github.com/bpradana/evmkit/indexer"
	"github.com/ethereum/go-ethereum/common"
)

// TransfersIndexer writes filtered ERC-20 transfers for multiple deployments.
// The example uses a PostgreSQL transfers table keyed by block hash and log index.
func TransfersIndexer(client *evmkit.Client, db *sql.DB, name string, deployments []indexer.Deployment, recipient common.Address) (*indexer.Indexer[*sql.Tx], error) {
	idx, err := indexer.New(client, db, indexer.Config{
		Name: name,
	})
	if err != nil {
		return nil, err
	}

	handler := OnTransfer(func(ctx context.Context, tx *sql.Tx, event contract.Event[TransferEvent]) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO transfers (token,sender,recipient,amount,block_hash,log_index) VALUES ($1,$2,$3,$4,$5,$6)",
			event.Raw.Address.Hex(), event.Value.From.Hex(), event.Value.To.Hex(), event.Value.Value.String(), event.Raw.BlockHash.Hex(), event.Raw.Index)

		return err
	}, TransferFilter{
		To: []common.Address{recipient},
	})
	err = idx.Register(IndexMany(deployments, handler)...)

	return idx, err
}
