package indexer

import (
	"reflect"
	"testing"
)

func TestMySQLMetadataParameters(t *testing.T) {
	query, args := mysqlQuery("SET owner=$2, lease_until=clock_timestamp() + $3 * interval '1 millisecond' WHERE name=$1 AND old_owner=$2", []any{"name", "owner", 123})
	if query != "SET owner=?, lease_until=TIMESTAMPADD(MICROSECOND, ? * 1000, SYSDATE(6)) WHERE name=? AND old_owner=?" ||
		!reflect.DeepEqual(args, []any{"owner", 123, "name", "owner"}) {
		t.Fatalf("translated query = %s %v", query, args)
	}
}
