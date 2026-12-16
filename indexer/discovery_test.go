package indexer

import (
	"context"
	"strings"
	"testing"

	"github.com/bpradana/evmkit/contract"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

func TestDiscoveryRejectsExistingStaticAddress(t *testing.T) {
	spec, err := contract.ParseABI(strings.NewReader(`[{"type":"event","name":"Created","inputs":[{"name":"child","type":"address","indexed":true}]}]`))
	if err != nil {
		t.Fatal(err)
	}

	type created struct {
		Child common.Address
	}

	event := spec.Events["Created"]
	factory, child := common.HexToAddress("0x01"), common.HexToAddress("0x02")
	subscription := On(event, func(context.Context, int, contract.Event[created]) error {
		return nil
	})
	source := WithDiscovery(Contract[int](Deployment{
		Address: factory,
	}), event, func(e contract.Event[created]) (common.Address, error) {
		return e.Value.Child, nil
	}, subscription)

	idx := &Indexer[int]{
		sources: []Source[int]{source, Contract(Deployment{
			Address: child,
		}, subscription)},
	}

	_, err = idx.discover([]types.Log{
		{
			Address: factory,
			Topics:  []common.Hash{event.ID, common.BytesToHash(child[:])},
		},
	}, nil)
	if err == nil {
		t.Fatal("discovery silently overwrote a static address")
	}
}
