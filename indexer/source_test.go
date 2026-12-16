package indexer

import (
	"context"
	"strings"
	"testing"

	"github.com/bpradana/evmkit/contract"
	"github.com/ethereum/go-ethereum/common"
)

func TestTypedTopicAlternatives(t *testing.T) {
	spec, err := contract.ParseABI(strings.NewReader(`[{"type":"event","name":"Set","inputs":[{"name":"value","type":"bytes32","indexed":true}]}]`))
	if err != nil {
		t.Fatal(err)
	}

	event := spec.Events["Set"]
	first, second := common.HexToHash("0x01"), common.HexToHash("0x02")
	sub := On(event, func(_ context.Context, _ int, _ contract.Event[struct {
		Value [32]byte
	}]) error {
		return nil
	}, []common.Hash{second, first, first})

	if sub.err != nil || len(sub.topics[1]) != 2 || sub.topics[1][0] != first {
		t.Fatalf("normalized alternatives = %v, %v", sub.topics, sub.err)
	}

	if !sub.matches([]common.Hash{event.ID, second}) || sub.matches([]common.Hash{event.ID, first, second}) {
		t.Fatal("topic filter did not enforce indexed shape")
	}
}
