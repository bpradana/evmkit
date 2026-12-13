// Package evmkit reads EVM state and submits signed transactions using
// go-ethereum addresses, transactions, logs, and ABI types.
//
// A Client owns its RPC connections and can be shared across goroutines.
// Use Client.WithSigner to make a Wallet, then check the Pending returned by
// Send. A send can reach the node even when its RPC request times out.
package evmkit
