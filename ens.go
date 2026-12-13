package evmkit

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

type ensResult struct {
	address common.Address
	expires time.Time
}

// ENS resolves a normalized ASCII ENS name through Ethereum mainnet.
func (c *Client) ENS(ctx context.Context, name string) (common.Address, error) {
	name = strings.ToLower(strings.TrimSuffix(name, "."))
	if name == "" || strings.ContainsFunc(name, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' && r != '.'
	}) {
		return common.Address{}, fmt.Errorf("%w: expected a normalized ASCII ENS name", ErrInvalidAddress)
	}

	if cached, ok := c.ensCache.Load(name); ok {
		result := cached.(ensResult)
		if time.Now().Before(result.expires) {
			return result.address, nil
		}
	}

	ctx, done, err := c.activity(ctx)
	if err != nil {
		return common.Address{}, err
	}
	defer done()

	mainnet := c
	if c.ChainID() != 1 {
		mainnet = c.ens
		if mainnet == nil {
			return common.Address{}, fmt.Errorf("%w: set WithENSResolver or WithENSRPC", ErrInvalidAddress)
		}
	}

	var node common.Hash

	labels := strings.Split(name, ".")
	for i := len(labels) - 1; i >= 0; i-- {
		if labels[i] == "" {
			return common.Address{}, ErrInvalidAddress
		}

		node = crypto.Keccak256Hash(node[:], crypto.Keccak256([]byte(labels[i])))
	}

	query := func(to common.Address, signature string) (common.Address, error) {
		data := append(crypto.Keccak256([]byte(signature))[:4:4], node[:]...)

		result, err := mainnet.Call(ctx, Call{
			To:   &to,
			Data: data,
		})
		if err != nil {
			return common.Address{}, err
		}

		if len(result) != 32 {
			return common.Address{}, ErrInvalidAddress
		}

		addr := common.BytesToAddress(result[12:])
		if addr == (common.Address{}) {
			return addr, ErrInvalidAddress
		}

		return addr, nil
	}

	resolver, err := query(common.HexToAddress("0x00000000000C2E074eC69A0dFb2997BA6C7d2e1e"), "resolver(bytes32)")
	if err != nil {
		return common.Address{}, err
	}

	address, err := query(resolver, "addr(bytes32)")
	if err == nil {
		c.ensCache.Store(name, ensResult{
			address,
			time.Now().Add(5 * time.Minute),
		})
	}

	return address, err
}
