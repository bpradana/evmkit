package nonce

import (
	"context"
	"math"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/ethereum/go-ethereum/common"
)

type nonceSource struct {
	value uint64
	calls atomic.Int32
}

func (s *nonceSource) PendingNonceAt(ctx context.Context, _ common.Address) (uint64, error) {
	s.calls.Add(1)
	return s.value, ctx.Err()
}

func TestLocalNonceConcurrentAndUnsignedReuse(t *testing.T) {
	source := &nonceSource{
		value: 9,
	}
	manager := Local(source)
	addr := common.HexToAddress("0x1")

	var wg sync.WaitGroup

	batch := make(chan uint64, 20)

	for range 20 {
		wg.Go(func() {
			n, err := manager.Next(t.Context(), addr)
			if err != nil {
				t.Error(err)
			}

			batch <- n
		})
	}

	wg.Wait()
	close(batch)

	seen := make(map[uint64]bool)
	for n := range batch {
		if seen[n] || n < 9 || n > 28 {
			t.Fatalf("nonce = %d", n)
		}

		seen[n] = true
	}

	if source.calls.Load() != 1 {
		t.Fatalf("node reads = %d", source.calls.Load())
	}

	manager.Done(addr, 9, true)
	manager.Done(addr, 10, false)
	manager.Done(addr, 10, false)

	if n, err := manager.Next(t.Context(), addr); n != 10 || err != nil {
		t.Fatalf("unsigned nonce = %d, %v", n, err)
	}

	if n, err := manager.Next(t.Context(), addr); n != 29 || err != nil {
		t.Fatalf("next nonce = %d, %v", n, err)
	}
}

func TestNonceExhaustionAndNodeStrategy(t *testing.T) {
	s := &nonceSource{
		value: math.MaxUint64,
	}

	address := common.Address{}
	if _, err := Local(s).Next(t.Context(), address); err == nil {
		t.Fatal("exhausted nonce accepted")
	}

	n := Node(s)
	if next, err := n.Next(t.Context(), address); next != math.MaxUint64 || err != nil {
		t.Fatalf("node nonce = %d, %v", next, err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := n.Next(ctx, address); err == nil {
		t.Fatal("canceled call succeeded")
	}
}
