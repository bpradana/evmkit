// Package deployment stores and verifies network-scoped contract deployment metadata.
package deployment

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	"github.com/ethereum/go-ethereum/common"
)

const maxManifest = 4 << 20

// Manifest is a versioned deployment registry for one network.
type Manifest struct {
	Version     int               `json:"version"`
	Network     string            `json:"network"`
	ChainID     uint64            `json:"chainId"`
	GenesisHash *common.Hash      `json:"genesisHash,omitempty"`
	Contracts   map[string]Record `json:"contracts"`
}

// Record describes one contract deployment. Missing optional fields represent unknown metadata.
type Record struct {
	Contract            string         `json:"contract"`
	Address             common.Address `json:"address"`
	Origin              string         `json:"origin,omitempty"`
	ABIProvider         string         `json:"abiProvider,omitempty"`
	Artifact            string         `json:"artifact,omitempty"`
	Compiler            string         `json:"compiler,omitempty"`
	Release             string         `json:"release,omitempty"`
	DeploymentBlock     *uint64        `json:"deploymentBlock,omitempty"`
	DeploymentBlockHash *common.Hash   `json:"deploymentBlockHash,omitempty"`
	DeploymentTxHash    *common.Hash   `json:"deploymentTxHash,omitempty"`
	ABIHash             *common.Hash   `json:"abiHash,omitempty"`
	RuntimeCodeHash     *common.Hash   `json:"runtimeCodeHash,omitempty"`
	Proxy               *Proxy         `json:"proxy,omitempty"`
	History             []Record       `json:"history,omitempty"`
}

// Proxy describes a proxy and optional transaction-ordered implementation history.
type Proxy struct {
	Kind           string         `json:"kind"`
	Implementation common.Address `json:"implementation"`
	History        []Upgrade      `json:"history,omitempty"`
}

// Upgrade records an implementation change at an exact position in chain history.
type Upgrade struct {
	Block            uint64         `json:"blockNumber"`
	TransactionIndex uint           `json:"transactionIndex"`
	TransactionHash  common.Hash    `json:"transactionHash"`
	Implementation   common.Address `json:"implementation"`
	Release          string         `json:"release,omitempty"`
	ABIHash          *common.Hash   `json:"abiHash,omitempty"`
	Artifact         string         `json:"artifact,omitempty"`
}

var (
	// ErrConflict indicates a concurrent manifest write or an unauthorized replacement.
	ErrConflict = errors.New("deployment: manifest conflict")
	// ErrUnknownStart means there is no verified starting block for the deployment.
	ErrUnknownStart = errors.New("deployment: set an explicit indexer start_block")
	identifier      = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$`)
)

// Resolve looks up an alias without performing RPC requests.
func (m *Manifest) Resolve(alias string) (Record, error) {
	rec, ok := m.Contracts[alias]
	if !ok {
		return Record{}, fmt.Errorf("deployment: unknown alias %q", alias)
	}

	return rec, nil
}

// Put adds an alias or explicitly replaces it, retaining its previous record.
func (m *Manifest) Put(alias string, r Record, replace bool) error {
	if !identifier.MatchString(alias) || len(r.History) != 0 {
		return errors.New("deployment: invalid alias or incoming history")
	}

	if current, exists := m.Contracts[alias]; exists {
		old := current
		old.History = nil
		a, _ := json.Marshal(old)

		b, _ := json.Marshal(r)
		if bytes.Equal(a, b) {
			return nil
		}

		if !replace {
			return fmt.Errorf("%w: %s currently %s (%s), proposed %s (%s); authorize replacement explicitly",
				ErrConflict, alias, old.Address, old.Contract, r.Address, r.Contract)
		}

		r.History = append(append([]Record(nil), current.History...), old)
	}

	if err := validateRecord(r); err != nil {
		return err
	}

	if m.Contracts == nil {
		m.Contracts = make(map[string]Record)
	}

	m.Contracts[alias] = r

	return nil
}

// Load reads a manifest without network access.
func Load(path string) (*Manifest, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = file.Close()
	}()

	data, err := io.ReadAll(io.LimitReader(file, maxManifest+1))
	if err != nil {
		return nil, err
	}

	if len(data) > maxManifest {
		return nil, errors.New("deployment: manifest exceeds 4 MiB")
	}

	if err := uniqueJSON(json.NewDecoder(bytes.NewReader(data)), 0); err != nil {
		return nil, err
	}

	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()

	var m Manifest
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("deployment: invalid manifest: %w", err)
	}

	if err := dec.Decode(new(any)); err != io.EOF {
		return nil, errors.New("deployment: expected one JSON document")
	}

	return &m, m.validate()
}

func uniqueJSON(dec *json.Decoder, depth int) error {
	if depth > 32 {
		return errors.New("deployment: JSON exceeds nesting limit")
	}

	token, err := dec.Token()
	if err != nil {
		return err
	}

	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}

	keys := make(map[string]bool)

	for dec.More() {
		if delim == '{' {
			key, err := dec.Token()
			if err != nil {
				return err
			}

			name, ok := key.(string)
			if !ok || keys[name] {
				return errors.New("deployment: duplicate or invalid JSON key")
			}

			keys[name] = true
		}

		if err := uniqueJSON(dec, depth+1); err != nil {
			return err
		}
	}

	_, err = dec.Token()

	return err
}

func (m *Manifest) validate() error {
	if m.Version != 1 || !identifier.MatchString(m.Network) || m.ChainID == 0 || m.Contracts == nil ||
		m.GenesisHash != nil && *m.GenesisHash == (common.Hash{}) {
		return errors.New("deployment: version 1, network, chainId and contracts are required")
	}

	for alias, record := range m.Contracts {
		if !identifier.MatchString(alias) {
			return errors.New("deployment: invalid alias")
		}

		if err := validateRecord(record); err != nil {
			return fmt.Errorf("deployment: %s: %w", alias, err)
		}
	}

	return nil
}

func validateRecord(r Record) error {
	for _, old := range r.History {
		if len(old.History) > 0 {
			return errors.New("deployment: nested replacement history")
		}

		if err := validateRecord(old); err != nil {
			return err
		}
	}

	if !identifier.MatchString(r.Contract) || r.Address == (common.Address{}) {
		return errors.New("deployment: contract definition and nonzero address required")
	}

	if r.Origin != "" && r.Origin != "managed" && r.Origin != "external" {
		return errors.New("deployment: unknown origin")
	}

	for _, hash := range []*common.Hash{r.ABIHash, r.RuntimeCodeHash, r.DeploymentBlockHash, r.DeploymentTxHash} {
		if hash != nil && *hash == (common.Hash{}) {
			return errors.New("deployment: optional hashes must be nonzero")
		}
	}

	if r.DeploymentBlock == nil && r.DeploymentBlockHash != nil {
		return errors.New("deployment: deploymentBlockHash requires deploymentBlock")
	}

	if r.Proxy == nil {
		return nil
	}

	if !identifier.MatchString(r.Proxy.Kind) || r.Proxy.Implementation == (common.Address{}) {
		return errors.New("deployment: proxy kind and nonzero implementation required")
	}

	for i, upgrade := range r.Proxy.History {
		if upgrade.Implementation == (common.Address{}) || upgrade.TransactionHash == (common.Hash{}) {
			return errors.New("deployment: upgrade requires implementation and transaction hash")
		}

		if i > 0 {
			prev := r.Proxy.History[i-1]
			if upgrade.Block < prev.Block || upgrade.Block == prev.Block && upgrade.TransactionIndex <= prev.TransactionIndex {
				return errors.New("deployment: upgrades must be strictly ordered by block and transaction index")
			}
		}
	}

	return nil
}

// Update serializes cooperating writers, reloads the latest manifest, and atomically replaces it.
// The callback must not retain the mutable manifest. An interrupted writer can leave a lock file.
func Update(path string, initial Manifest, change func(*Manifest) error) (returned error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	lockPath := path + ".lock"

	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%w: another writer owns %s", ErrConflict, lockPath)
	}

	if err != nil {
		return err
	}

	defer func() {
		returned = errors.Join(returned, os.Remove(lockPath))
	}()

	if err := lock.Close(); err != nil {
		return err
	}

	m, err := Load(path)
	if errors.Is(err, fs.ErrNotExist) {
		m = &initial
	} else if err != nil {
		return err
	}

	if m.Network != initial.Network || m.ChainID != initial.ChainID ||
		m.GenesisHash != nil && (initial.GenesisHash == nil || *m.GenesisHash != *initial.GenesisHash) {
		return errors.New("deployment: manifest network identity differs")
	}

	if m.GenesisHash == nil {
		m.GenesisHash = initial.GenesisHash
	}

	if err := change(m); err != nil {
		return err
	}

	if err := m.validate(); err != nil {
		return err
	}

	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}

	data = append(data, '\n')
	if len(data) > maxManifest {
		return errors.New("deployment: serialized manifest exceeds 4 MiB")
	}

	current, err := os.ReadFile(path)
	if err == nil && bytes.Equal(current, data) {
		return nil
	}

	file, err := os.CreateTemp(dir, ".evmkit-deployment-*")
	if err != nil {
		return err
	}

	tmp := file.Name()
	defer func() {
		_ = os.Remove(tmp)
	}()

	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
		return err
	}

	return os.Rename(tmp, path)
}

// StartBlock returns the explicit override or a block backed by recorded direct-deployment evidence.
func (r Record) StartBlock(override *uint64) (uint64, error) {
	if override != nil {
		return *override, nil
	}

	if r.DeploymentBlock == nil || r.DeploymentBlockHash == nil || r.DeploymentTxHash == nil {
		return 0, ErrUnknownStart
	}

	return *r.DeploymentBlock, nil
}

// HistoricalUpgrade selects the last upgrade strictly before a transaction.
// An upgrade at the same transaction index requires execution ordering evidence.
func (p Proxy) HistoricalUpgrade(block uint64, txIndex uint) (Upgrade, bool) {
	var (
		found Upgrade
		known bool
	)

	for _, u := range p.History {
		if u.Block == block && u.TransactionIndex == txIndex {
			return Upgrade{}, false
		}

		if u.Block > block || u.Block == block && u.TransactionIndex > txIndex {
			break
		}

		found, known = u, true
	}

	return found, known
}
