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
	Permit2       string
	EntryPointV07 string
	EntryPointV08 string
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

// Polygon returns the Polygon PoS mainnet preset.
func Polygon() Chain {
	return Lookup(137)
}

// BSC returns the BNB Smart Chain mainnet preset.
func BSC() Chain {
	return Lookup(56)
}

// Avalanche returns the Avalanche C-Chain mainnet preset.
func Avalanche() Chain {
	return Lookup(43114)
}

// Linea returns the Linea mainnet preset.
func Linea() Chain {
	return Lookup(59144)
}

// ZkSync returns the ZKsync Era mainnet preset.
func ZkSync() Chain {
	return Lookup(324)
}

// BaseSepolia returns the Base Sepolia testnet preset.
func BaseSepolia() Chain {
	return Lookup(84532)
}

// ArbitrumSepolia returns the Arbitrum Sepolia testnet preset.
func ArbitrumSepolia() Chain {
	return Lookup(421614)
}

// OptimismSepolia returns the OP Sepolia testnet preset.
func OptimismSepolia() Chain {
	return Lookup(11155420)
}

// Hoodi returns the Ethereum Hoodi testnet preset.
func Hoodi() Chain {
	return Lookup(560048)
}

// Anvil returns the default local Foundry Anvil preset.
func Anvil() Chain {
	return Lookup(31337)
}

// Lookup returns known metadata or a generic preset for id.
func Lookup(id uint64) Chain {
	c := Custom(id, "EVM", "ETH")
	switch id {
	case 1, 10, 56, 137, 8453, 42161, 43114:
		c.Permit2 = "0x000000000022D473030F116dDEE9F6B43aC78BA3"
	}

	switch id {
	case 1, 10, 56, 137, 8453, 42161, 43114, 11155111:
		c.EntryPointV07 = "0x0000000071727De22E5E9d8BAf0edAc6f37da032"
		c.EntryPointV08 = "0x4337084D9E255Ff0702461CF8895CE9E3b5Ff108"
	}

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
	case 137:
		c.Name, c.Currency, c.RPC, c.Explorer, c.BlockTime = "Polygon PoS", "POL", []string{"https://polygon-bor-rpc.publicnode.com"}, "https://polygonscan.com", 2*time.Second
	case 56:
		c.Name, c.Currency, c.RPC, c.Explorer = "BNB Smart Chain", "BNB", []string{"https://bsc-dataseed.bnbchain.org"}, "https://bscscan.com"
	case 43114:
		c.Name, c.Currency, c.RPC, c.Explorer = "Avalanche C-Chain", "AVAX", []string{"https://api.avax.network/ext/bc/C/rpc"}, "https://snowtrace.io"
	case 59144:
		c.Name, c.RPC, c.Explorer, c.BlockTime = "Linea", []string{"https://rpc.linea.build"}, "https://lineascan.build", 2*time.Second
	case 324:
		c.Name, c.RPC, c.Explorer = "ZKsync Era", []string{"https://mainnet.era.zksync.io"}, "https://explorer.zksync.io"
		c.Multicall3 = "0xF9cda624FBC7e059355ce98a31693d299FACd963"

		return c
	case 11155111:
		c.Name, c.RPC, c.Explorer, c.BlockTime, c.Testnet = "Sepolia", []string{"https://ethereum-sepolia-rpc.publicnode.com"}, "https://sepolia.etherscan.io", 12*time.Second, true
	case 84532:
		c.Name, c.RPC, c.Explorer, c.BlockTime, c.L1FeeModel, c.Testnet = "Base Sepolia", []string{"https://sepolia.base.org"}, "https://sepolia.basescan.org", 2*time.Second, "op", true
	case 421614:
		c.Name, c.RPC, c.Explorer, c.BlockTime, c.L1FeeModel, c.Testnet = "Arbitrum Sepolia", []string{"https://sepolia-rollup.arbitrum.io/rpc"}, "https://sepolia.arbiscan.io", 250*time.Millisecond, "arbitrum", true
	case 11155420:
		c.Name, c.RPC, c.Explorer, c.BlockTime, c.L1FeeModel, c.Testnet = "OP Sepolia", []string{"https://sepolia.optimism.io"}, "https://sepolia-optimism.etherscan.io", 2*time.Second, "op", true
	case 560048:
		c.Name, c.RPC, c.Explorer, c.BlockTime, c.Testnet = "Hoodi", []string{"https://ethereum-hoodi-rpc.publicnode.com"}, "https://hoodi.etherscan.io", 12*time.Second, true

		return c
	case 31337:
		c.Name, c.RPC, c.Testnet = "Anvil", []string{"http://127.0.0.1:8545"}, true

		return c
	default:
		return c
	}

	c.Multicall3 = multicall

	return c
}
