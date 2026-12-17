package deployment_test

import (
	"strings"
	"testing"

	"github.com/bpradana/evmkit/deployment"
	"github.com/ethereum/go-ethereum/common"
)

func TestReadFoundryCreation(t *testing.T) {
	a := common.Address{1}.Hex()
	h := common.Hash{2}.Hex()
	raw := `{"transactions":[{"transactionType":"CREATE2","contractName":"Test","contractAddress":"` + a + `","hash":"` + h + `"},{"transactionType":"CALL"}]}`

	got, err := deployment.ReadFoundry(strings.NewReader(raw))
	if err != nil || len(got) != 1 || got[0].Kind != "CREATE2" {
		t.Fatalf("foundry claims = %v, %v", got, err)
	}
}
