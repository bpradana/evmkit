package contract

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
)

const explorerResponseLimit = 8 << 20

var (
	implementationSlot = proxySlot("eip1967.proxy.implementation")
	beaconSlot         = proxySlot("eip1967.proxy.beacon")
)

// VerifiedABIOptions configures an optional Etherscan fallback after Sourcify.
type VerifiedABIOptions struct {
	EtherscanKey string
	HTTPClient   *http.Client
}

// FromAddress fetches a verified ABI and binds it to address. It follows
// EIP-1967 and standard EIP-1167 proxies while preserving the call address.
func FromAddress(ctx context.Context, client *evmkit.Client, address common.Address, options ...VerifiedABIOptions) (*Contract, error) {
	result, err := FetchVerifiedABI(ctx, client, address, options...)
	if err != nil {
		return nil, err
	}

	return FromABI(client, address, string(result.ABI))
}

// VerifiedABI contains the ABI and address whose source was verified.
type VerifiedABI struct {
	ABI            json.RawMessage
	Implementation common.Address
	Provider       string
}

// FetchVerifiedABI resolves a supported proxy at a fixed block height and
// retrieves the verified ABI. It never fetches deployment bytecode.
func FetchVerifiedABI(ctx context.Context, client *evmkit.Client, address common.Address, options ...VerifiedABIOptions) (VerifiedABI, error) {
	if client == nil || address == (common.Address{}) || len(options) > 1 {
		return VerifiedABI{}, fmt.Errorf("%w: provide a client, contract address, and at most one options value", evmkit.ErrInvalidAddress)
	}

	var config VerifiedABIOptions
	if len(options) == 1 {
		config = options[0]
	}

	if config.HTTPClient == nil {
		config.HTTPClient = &http.Client{
			Timeout: 15 * time.Second,
		}
	}

	height, err := client.BlockNumber(ctx)
	if err != nil {
		return VerifiedABI{}, err
	}

	implementation, err := resolveImplementation(ctx, client, address, evmkit.AtBlock(height))
	if err != nil {
		return VerifiedABI{}, err
	}

	source, provider, err := lookupVerifiedABI(ctx, config, client.ChainID(), implementation)
	if err != nil {
		return VerifiedABI{}, err
	}

	return VerifiedABI{
		ABI:            source,
		Provider:       provider,
		Implementation: implementation,
	}, nil
}

func resolveImplementation(ctx context.Context, client *evmkit.Client, address common.Address, block evmkit.BlockRef) (common.Address, error) {
	visited := make(map[common.Address]bool)

	for range 8 {
		if visited[address] {
			return common.Address{}, fmt.Errorf("contract: proxy cycle at %s", address)
		}

		visited[address] = true

		code, err := client.Code(ctx, address, block)
		if err != nil {
			return common.Address{}, err
		}

		if len(code) == 0 {
			return common.Address{}, fmt.Errorf("%w: no bytecode at %s", evmkit.ErrNotFound, address)
		}

		next, err := proxyImplementation(ctx, client, address, code, block)
		if err != nil {
			return common.Address{}, err
		}

		if next == (common.Address{}) {
			return address, nil
		}

		address = next
	}

	return common.Address{}, errors.New("contract: proxy delegation exceeds eight addresses")
}

func proxyImplementation(ctx context.Context, client *evmkit.Client, address common.Address, code []byte, block evmkit.BlockRef) (common.Address, error) {
	prefix := common.FromHex("363d3d373d3d3d363d73")

	suffix := common.FromHex("5af43d82803e903d91602b57fd5bf3")
	if len(code) == len(prefix)+common.AddressLength+len(suffix) && bytes.HasPrefix(code, prefix) && bytes.HasSuffix(code, suffix) {
		return common.BytesToAddress(code[len(prefix) : len(prefix)+common.AddressLength]), nil
	}

	implementation, err := storageAddress(ctx, client, address, implementationSlot, block)
	if err != nil || implementation != (common.Address{}) {
		return implementation, err
	}

	beacon, err := storageAddress(ctx, client, address, beaconSlot, block)
	if err != nil || beacon == (common.Address{}) {
		return beacon, err
	}

	data, err := client.Call(ctx, evmkit.Call{
		To:   &beacon,
		Data: common.FromHex("5c60da1b"), // implementation()
	}, block)
	if err != nil {
		return common.Address{}, err
	}

	implementation, err = wordAddress(data)
	if err != nil {
		return common.Address{}, err
	}

	if implementation == (common.Address{}) {
		return common.Address{}, fmt.Errorf("%w: beacon %s has no implementation", evmkit.ErrNotFound, beacon)
	}

	return implementation, nil
}

func storageAddress(ctx context.Context, client *evmkit.Client, address common.Address, slot common.Hash, block evmkit.BlockRef) (common.Address, error) {
	var data hexutil.Bytes

	if err := client.RPC().CallContext(ctx, &data, "eth_getStorageAt", address, slot, block); err != nil {
		return common.Address{}, err
	}

	return wordAddress(data)
}

func wordAddress(data []byte) (common.Address, error) {
	if len(data) != common.HashLength || !bytes.Equal(data[:12], make([]byte, 12)) {
		return common.Address{}, fmt.Errorf("%w: expected a 32-byte ABI address word", evmkit.ErrInvalidRPCResponse)
	}

	return common.BytesToAddress(data), nil
}

func proxySlot(name string) common.Hash {
	slot := crypto.Keccak256Hash([]byte(name)).Big()

	return common.BigToHash(slot.Sub(slot, big.NewInt(1)))
}

func lookupVerifiedABI(ctx context.Context, config VerifiedABIOptions, chainID uint64, address common.Address) (json.RawMessage, string, error) {
	sourcify := fmt.Sprintf("https://sourcify.dev/server/v2/contract/%d/%s?fields=abi", chainID, address)

	var source struct {
		ABI json.RawMessage
	}

	err := fetchExplorer(ctx, config.HTTPClient, sourcify, &source)
	if err == nil {
		err = validateVerifiedABI(source.ABI)
	}

	if err == nil {
		return source.ABI, "sourcify", nil
	}

	sourcifyErr := fmt.Errorf("contract: Sourcify ABI for %s on chain %d: %w", address, chainID, err)
	if config.EtherscanKey == "" || ctx.Err() != nil {
		return nil, "", sourcifyErr
	}

	query := url.Values{
		"chainid": {strconv.FormatUint(chainID, 10)},
		"module":  {"contract"},
		"action":  {"getabi"},
		"address": {address.Hex()},
		"apikey":  {config.EtherscanKey},
	}

	var fallback struct {
		Status string
		Result string
	}

	if err := fetchExplorer(ctx, config.HTTPClient, "https://api.etherscan.io/v2/api?"+query.Encode(), &fallback); err != nil {
		return nil, "", errors.Join(sourcifyErr, fmt.Errorf("contract: Etherscan ABI: %w", err))
	}

	if fallback.Status != "1" {
		return nil, "", errors.Join(sourcifyErr, errors.New("contract: Etherscan ABI lookup failed; check contract verification and API access"))
	}

	data := json.RawMessage(fallback.Result)
	if err := validateVerifiedABI(data); err != nil {
		return nil, "", errors.Join(sourcifyErr, fmt.Errorf("contract: Etherscan ABI: %w", err))
	}

	return data, "etherscan", nil
}

func validateVerifiedABI(data json.RawMessage) error {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || data[0] != '[' {
		return errors.New("verified ABI is missing")
	}

	_, err := ParseABI(bytes.NewReader(data))

	return err
}

func fetchExplorer(ctx context.Context, client *http.Client, endpoint string, target any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return errors.New("invalid explorer request")
	}

	response, err := client.Do(request)
	if err != nil {
		var fetchError *url.Error
		if errors.As(err, &fetchError) {
			return fetchError.Err
		}

		return err
	}
	defer func() {
		_ = response.Body.Close()
	}()

	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP status %d", response.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(response.Body, explorerResponseLimit+1))
	if err != nil {
		return err
	}

	if len(data) > explorerResponseLimit {
		return errors.New("explorer response exceeds maximum size")
	}

	return json.Unmarshal(data, target)
}

// ProxyImplementation checks standard minimal, EIP-1967 implementation and beacon proxies.
// It returns the zero address when no supported proxy pattern is observed.
func ProxyImplementation(ctx context.Context, client *evmkit.Client, address common.Address, code []byte, block evmkit.BlockRef) (common.Address, error) {
	return proxyImplementation(ctx, client, address, code, block)
}
