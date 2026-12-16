import { createConfig } from "ponder";
import { parseAbi } from "viem";

export default createConfig({
  chains: {
    mainnet: { id: 1, rpc: process.env.BENCH_RPC! },
  },
  contracts: {
    USDC: {
      abi: parseAbi([
        "event Transfer(address indexed from, address indexed to, uint256 value)",
      ]),
      chain: "mainnet",
      address: "0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48",
      startBlock: 24_000_000,
      endBlock: 24_000_031,
    },
  },
});
