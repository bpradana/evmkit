package indexer

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// Dialect selects the metadata SQL used on the adapter's connection.
type Dialect uint8

const (
	// PostgreSQL is the default.
	PostgreSQL Dialect = iota
	// MySQL uses transactional InnoDB tables on MySQL 8.4.
	MySQL
)

func (i *Indexer[T]) transact(ctx context.Context, apply func(T, Queries) error) error {
	if i.cfg.Dialect == PostgreSQL {
		return i.db.Transact(ctx, apply)
	}

	return i.db.Transact(ctx, func(tx T, q Queries) error {
		return apply(tx, mysqlQueries{
			Queries: q,
		})
	})
}

type mysqlQueries struct {
	Queries
}

var postgresParameter = regexp.MustCompile(`\$([1-9][0-9]*)`)
var postgresInterval = regexp.MustCompile(`clock_timestamp\(\) \+ (\$[0-9]+) \* interval '1 millisecond'`)

func mysqlQuery(query string, args []any) (string, []any) {
	query = postgresInterval.ReplaceAllString(query, `TIMESTAMPADD(MICROSECOND, ${1} * 1000, SYSDATE(6))`)
	query = strings.ReplaceAll(query, "clock_timestamp()", "SYSDATE(6)")

	var ordered []any

	query = postgresParameter.ReplaceAllStringFunc(query, func(parameter string) string {
		index, _ := strconv.Atoi(parameter[1:])
		ordered = append(ordered, args[index-1])

		return "?"
	})

	return query, ordered
}

func (q mysqlQueries) Exec(ctx context.Context, query string, args ...any) error {
	query, args = mysqlQuery(query, args)

	return q.Queries.Exec(ctx, query, args...)
}

func (q mysqlQueries) QueryRow(ctx context.Context, query string, args ...any) Row {
	query, args = mysqlQuery(query, args)

	return q.Queries.QueryRow(ctx, query, args...)
}

func migrateMySQL(ctx context.Context, q Queries) error {
	for _, ddl := range []string{
		`CREATE TABLE IF NOT EXISTS evmkit_indexer_checkpoints (
			name varbinary(255) PRIMARY KEY,
			schema_version int NOT NULL DEFAULT 1,
			chain_id varchar(20) NOT NULL,
			genesis binary(32) NOT NULL,
			sources binary(32) NOT NULL,
			source_config longblob NOT NULL,
			last_failure blob,
			projection varbinary(255) NOT NULL,
			finality varchar(64) NOT NULL,
			block_number bigint,
			block_hash binary(32),
			updated_at timestamp(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
			owner varbinary(64),
			lease_until timestamp(6)
		) ENGINE=InnoDB`,
		`CREATE TABLE IF NOT EXISTS evmkit_indexer_blocks (
			name varbinary(255) NOT NULL,
			block_number bigint NOT NULL,
			block_hash binary(32) NOT NULL,
			parent_hash binary(32) NOT NULL,
			logs longblob NOT NULL,
			PRIMARY KEY (name, block_number),
			FOREIGN KEY (name) REFERENCES evmkit_indexer_checkpoints(name)
		) ENGINE=InnoDB`,
		`CREATE TABLE IF NOT EXISTS evmkit_indexer_discoveries (
			name varbinary(255) NOT NULL,
			address binary(20) NOT NULL,
			factory int NOT NULL,
			rule int NOT NULL,
			start_block bigint NOT NULL,
			block_hash binary(32) NOT NULL,
			log_index bigint NOT NULL,
			PRIMARY KEY (name,address),
			FOREIGN KEY (name) REFERENCES evmkit_indexer_checkpoints(name)
		) ENGINE=InnoDB`,
	} {
		if err := q.Exec(ctx, ddl); err != nil {
			return err
		}
	}

	var count int

	err := q.QueryRow(ctx, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE()
		AND table_name IN ('evmkit_indexer_checkpoints','evmkit_indexer_blocks','evmkit_indexer_discoveries') AND engine='InnoDB'`).Scan(&count)
	if err != nil {
		return err
	}

	if count != 3 {
		return errors.New("indexer: MySQL metadata tables must use InnoDB")
	}

	return nil
}
