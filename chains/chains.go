// Package chains provides EVM network metadata and configuration presets.
package chains

import "time"

// Chain describes an EVM network. RPCs are ordered by preference.
type Chain struct {
	ID            uint64
	Name          string
	Currency      string
	BlockTime     time.Duration
	RPC           []string
	Explorer      string
	Multicall3    string
	Confirmations uint64
	ENSChainID    uint64
	L1FeeModel    string
	Testnet       bool
}

const multicall = "0xcA11bde05977b3631167028862bE2a173976CA11"

// Custom constructs a chain with conservative defaults and optional RPC URLs.
func Custom(id uint64, name, currency string, rpc ...string) Chain {
	return Chain{
		ID:            id,
		Name:          name,
		Currency:      currency,
		RPC:           append([]string(nil), rpc...),
		BlockTime:     time.Second,
		Confirmations: 1,
		ENSChainID:    1,
	}
}

// Ethereum returns the Ethereum mainnet preset.
func Ethereum() Chain {
	return Lookup(1)
}

// Base returns the Base mainnet preset.
func Base() Chain {
	return Lookup(8453)
}

// Arbitrum returns the Arbitrum One preset.
func Arbitrum() Chain {
	return Lookup(42161)
}

// Optimism returns the OP Mainnet preset.
func Optimism() Chain {
	return Lookup(10)
}

// Scroll returns the Scroll mainnet preset.
func Scroll() Chain {
	return Lookup(534352)
}

// Sepolia returns the Ethereum Sepolia preset.
func Sepolia() Chain {
	return Lookup(11155111)
}

// Lookup returns known metadata or a generic preset for id.
func Lookup(id uint64) Chain {
	c := Custom(id, "EVM", "ETH")
	switch id {
	case 1:
		c.Name, c.RPC, c.Explorer, c.BlockTime, c.Confirmations = "Ethereum", []string{"https://ethereum-rpc.publicnode.com"}, "https://etherscan.io", 12*time.Second, 2
	case 8453:
		c.Name, c.RPC, c.Explorer, c.BlockTime, c.L1FeeModel = "Base", []string{"https://mainnet.base.org"}, "https://basescan.org", 2*time.Second, "op"
	case 42161:
		c.Name, c.RPC, c.Explorer, c.BlockTime, c.L1FeeModel = "Arbitrum One", []string{"https://arb1.arbitrum.io/rpc"}, "https://arbiscan.io", 250*time.Millisecond, "arbitrum"
	case 10:
		c.Name, c.RPC, c.Explorer, c.BlockTime, c.L1FeeModel = "OP Mainnet", []string{"https://mainnet.optimism.io"}, "https://optimistic.etherscan.io", 2*time.Second, "op"
	case 534352:
		c.Name, c.RPC, c.Explorer, c.BlockTime, c.L1FeeModel = "Scroll", []string{"https://rpc.scroll.io"}, "https://scrollscan.com", 3*time.Second, "scroll"
	case 11155111:
		c.Name, c.RPC, c.Explorer, c.BlockTime, c.Testnet = "Sepolia", []string{"https://ethereum-sepolia-rpc.publicnode.com"}, "https://sepolia.etherscan.io", 12*time.Second, true
	case 84532:
		c.Name, c.RPC, c.Explorer, c.BlockTime, c.L1FeeModel, c.Testnet = "Base Sepolia", []string{"https://sepolia.base.org"}, "https://sepolia.basescan.org", 2*time.Second, "op", true
	case 421614:
		c.Name, c.RPC, c.Explorer, c.BlockTime, c.L1FeeModel, c.Testnet = "Arbitrum Sepolia", []string{"https://sepolia-rollup.arbitrum.io/rpc"}, "https://sepolia.arbiscan.io", 250*time.Millisecond, "arbitrum", true
	default:
		return c
	}

	c.Multicall3 = multicall

	return c
}
