package chains

import (
	"testing"
	"time"
)

func TestChainPresetsAreIndependent(t *testing.T) {
	presets := []struct {
		chain   Chain
		id      uint64
		testnet bool
		fee     string
	}{
		{
			Ethereum(),
			1,
			false,
			"",
		}, {
			Base(),
			8453,
			false,
			"op",
		}, {
			Arbitrum(),
			42161,
			false,
			"arbitrum",
		}, {
			Optimism(),
			10,
			false,
			"op",
		},
		{
			Scroll(),
			534352,
			false,
			"scroll",
		}, {
			Sepolia(),
			11155111,
			true,
			"",
		}, {
			Lookup(84532),
			84532,
			true,
			"op",
		}, {
			Lookup(421614),
			421614,
			true,
			"arbitrum",
		},
	}
	for _, p := range presets {
		c := p.chain
		if c.ID != p.id || c.Testnet != p.testnet || c.L1FeeModel != p.fee || c.Multicall3 == "" || c.ENSChainID != 1 || c.BlockTime <= 0 || len(c.RPC) == 0 {
			t.Errorf("preset = %+v", c)
		}

		c.RPC[0] = "changed"
		if Lookup(p.id).RPC[0] == "changed" {
			t.Fatalf("mutable RPC preset for %d", p.id)
		}
	}

	if Ethereum().Confirmations != 2 || Base().Confirmations != 1 {
		t.Fatal("unexpected preset confirmations")
	}
}

func TestCustomCopiesEndpointsAndUsesDefaults(t *testing.T) {
	rpc := []string{"http://one.example"}
	c := Custom(99, "Demo", "COIN", rpc...)
	rpc[0] = "modified"

	if c.RPC[0] != "http://one.example" || c.BlockTime != time.Second || c.Confirmations != 1 {
		t.Fatalf("custom = %+v", c)
	}

	if unknown := Lookup(10001); unknown.ID != 10001 || unknown.Name != "EVM" || len(unknown.RPC) != 0 {
		t.Fatalf("unknown preset = %+v", unknown)
	}
}
