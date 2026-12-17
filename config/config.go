// Package config loads optional evmkit project configuration without opening connections.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"go/token"
	"io"
	"maps"
	"math/big"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"go.yaml.in/yaml/v3"
)

const maxFile = 1 << 20

// Config describes a project. RPC and storage values may contain environment references.
type Config struct {
	Version        int                 `yaml:"version" json:"version"`
	Project        Project             `yaml:"project" json:"project"`
	DefaultNetwork string              `yaml:"default_network" json:"default_network,omitempty"`
	Networks       map[string]Network  `yaml:"networks" json:"networks,omitempty"`
	Contracts      map[string]Contract `yaml:"contracts" json:"contracts,omitempty"`
	Deployments    Deployments         `yaml:"deployments" json:"deployments"`
	Storage        *Storage            `yaml:"storage" json:"storage,omitempty"`
	Transactions   TransactionPolicy   `yaml:"transactions" json:"transactions,omitzero"`
	Indexers       map[string]Indexer  `yaml:"indexers" json:"indexers,omitempty"`
	path           string
}

// Project identifies the application.
type Project struct {
	Name string `yaml:"name" json:"name"`
}

// Network specifies the expected chain and ordered providers.
type Network struct {
	ChainID      uint64            `yaml:"chain_id" json:"chain_id"`
	RPC          []string          `yaml:"rpc" json:"-"`
	Transactions TransactionPolicy `yaml:"transactions" json:"transactions,omitzero"`
}

// TransactionPolicy contains optional settings for application-owned writers.
type TransactionPolicy struct {
	MaxFeeWei     string  `yaml:"max_fee_wei" json:"max_fee_wei,omitempty"`
	Confirmations *uint64 `yaml:"confirmations" json:"confirmations,omitempty"`
	Simulation    *bool   `yaml:"simulation" json:"simulation,omitempty"`
}

var decimalWei = regexp.MustCompile(`^[0-9]{1,78}$`)

// MaxFee parses the configured ceiling into an exact amount. A nil result uses the client default.
func (p TransactionPolicy) MaxFee() (*big.Int, error) {
	if p.MaxFeeWei == "" {
		return nil, nil
	}

	if decimalWei.MatchString(p.MaxFeeWei) {
		fee, ok := new(big.Int).SetString(p.MaxFeeWei, 10)
		if ok && fee.Sign() > 0 && fee.BitLen() <= 256 {
			return fee, nil
		}
	}

	return nil, errors.New("max_fee_wei: expected a positive uint256 decimal amount")
}

func (p TransactionPolicy) overlay(over TransactionPolicy) TransactionPolicy {
	if over.MaxFeeWei != "" {
		p.MaxFeeWei = over.MaxFeeWei
	}

	if over.Confirmations != nil {
		p.Confirmations = over.Confirmations
	}

	if over.Simulation != nil {
		p.Simulation = over.Simulation
	}

	if p.Confirmations != nil {
		d := *p.Confirmations
		p.Confirmations = &d
	}

	if p.Simulation != nil {
		enabled := *p.Simulation
		p.Simulation = &enabled
	}

	return p
}

// Contract describes one ABI shared by any number of deployments.
type Contract struct {
	ABI      string `yaml:"abi" json:"abi,omitempty"`
	Artifact string `yaml:"artifact" json:"artifact,omitempty"`
	Package  string `yaml:"package" json:"package"`
	Output   string `yaml:"output" json:"output"`
	Indexer  bool   `yaml:"indexer" json:"indexer,omitempty"`
}

// Input returns the configured ABI or artifact path.
func (c Contract) Input() string {
	if c.ABI != "" {
		return c.ABI
	}

	return c.Artifact
}

// Deployments configures the manifest directory.
type Deployments struct {
	Directory string `yaml:"directory" json:"directory"`
}

// Storage holds an optional application-owned database connection setting.
type Storage struct {
	Driver string `yaml:"driver" json:"driver"`
	DSN    string `yaml:"dsn" json:"-"`
}

// ResolveDSN expands the DSN only when the application requests it.
func (s Storage) ResolveDSN() (string, error) {
	return expand("storage.dsn", s.DSN)
}

// Indexer holds settings an application can pass to its indexer.
type Indexer struct {
	Network           string   `yaml:"network" json:"network"`
	Finality          string   `yaml:"finality" json:"finality,omitempty"`
	Confirmations     uint64   `yaml:"confirmations" json:"confirmations,omitempty"`
	RollbackRetention uint64   `yaml:"rollback_retention" json:"rollback_retention,omitempty"`
	PollInterval      string   `yaml:"poll_interval" json:"poll_interval,omitempty"`
	Backfill          Backfill `yaml:"backfill" json:"backfill"`
	RetryAttempts     int      `yaml:"retry_attempts" json:"retry_attempts,omitempty"`
	Sources           []Source `yaml:"sources" json:"sources"`
}

// Backfill selects indexer RPC concurrency and numeric range size.
type Backfill struct {
	Workers    int `yaml:"workers" json:"workers,omitempty"`
	BlockRange int `yaml:"block_range" json:"block_range,omitempty"`
}

// Source references a deployment alias or an explicit contract address.
type Source struct {
	Deployment string  `yaml:"deployment" json:"deployment,omitempty"`
	Contract   string  `yaml:"contract" json:"contract,omitempty"`
	Address    string  `yaml:"address" json:"address,omitempty"`
	StartBlock *uint64 `yaml:"start_block" json:"start_block,omitempty"`
}

var namePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,127}$`)
var envPattern = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(?::-([^{}]*))?\}`)

// ValidName reports whether a name is suitable for use in project metadata.
func ValidName(name string) bool {
	return namePattern.MatchString(name)
}

// Discover uses an explicit path, EVMKIT_CONFIG, then the nearest evmkit.yaml up to the repository root.
func Discover(explicit string) (string, error) {
	if explicit == "" {
		explicit = os.Getenv("EVMKIT_CONFIG")
	}

	if explicit != "" {
		return filepath.Abs(explicit)
	}

	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}

	for {
		path := filepath.Join(dir, "evmkit.yaml")
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			return path, err
		}

		_, gitErr := os.Stat(filepath.Join(dir, ".git"))
		if filepath.Dir(dir) == dir || !errors.Is(gitErr, os.ErrNotExist) {
			return "", &os.PathError{
				Op:   "discover",
				Path: "evmkit.yaml",
				Err:  os.ErrNotExist,
			}
		}

		dir = filepath.Dir(dir)
	}
}

// Load parses and validates version 1. It does not resolve environment variables.
func Load(path string) (*Config, error) {
	path, err := Discover(path)
	if err != nil {
		return nil, err
	}

	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = file.Close()
	}()

	data, err := io.ReadAll(io.LimitReader(file, maxFile+1))
	if err != nil {
		return nil, err
	}

	if len(data) > maxFile {
		return nil, fmt.Errorf("%s: configuration exceeds 1 MiB", path)
	}
	// Parse a node first to reject aliases and to avoid echoing secret-bearing scalar values.
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil {
		return nil, fmt.Errorf("%s: invalid YAML syntax", path)
	}

	if err := validateNode(&document, 0); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	var c Config

	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)

	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, safeYAMLError(err))
	}

	if err := dec.Decode(&document); err != io.EOF {
		return nil, fmt.Errorf("%s: expected one YAML document", path)
	}

	c.path = path
	if c.Deployments.Directory == "" {
		c.Deployments.Directory = "deployments"
	}

	if err := c.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	return &c, nil
}

func validateNode(n *yaml.Node, depth int) error {
	if depth > 32 || n.Kind == yaml.AliasNode || n.Anchor != "" || n.Tag == "!!merge" {
		return fmt.Errorf("line %d: YAML anchors, merges and nesting beyond 32 levels are unsupported", n.Line)
	}

	if n.Kind == yaml.MappingNode {
		keys := make(map[string]bool)

		for i := 0; i < len(n.Content); i += 2 {
			key := n.Content[i]
			if key.Kind != yaml.ScalarNode || key.Tag != "!!str" || keys[key.Value] {
				return fmt.Errorf("line %d: expected a unique string key", key.Line)
			}

			keys[key.Value] = true
		}
	}

	for _, child := range n.Content {
		if err := validateNode(child, depth+1); err != nil {
			return err
		}
	}

	return nil
}

var yamlIssue = regexp.MustCompile(`^line ([0-9]+): (?:field ([a-z_]+) not found|cannot unmarshal)`)

func safeYAMLError(err error) error {
	var types *yaml.TypeError
	if errors.As(err, &types) && len(types.Errors) > 0 {
		match := yamlIssue.FindStringSubmatch(types.Errors[0])
		if match != nil && match[2] != "" {
			return fmt.Errorf("line %s: unknown field %s", match[1], match[2])
		}

		if match != nil {
			return fmt.Errorf("line %s: invalid value type", match[1])
		}
	}

	return errors.New("invalid configuration structure")
}

// Path resolves a project-relative path against the configuration directory.
func (c *Config) Path(path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}

	return filepath.Join(filepath.Dir(c.path), path)
}

// Network selects an explicit or default network without expanding RPC credentials.
func (c *Config) Network(name string) (string, Network, error) {
	if name == "" {
		name = c.DefaultNetwork
	}

	n, ok := c.Networks[name]
	if !ok {
		return "", Network{}, errors.New("select a configured network with --network or default_network")
	}

	n.RPC = slices.Clone(n.RPC)
	n.Transactions = c.Transactions.overlay(n.Transactions)

	return name, n, nil
}

// Endpoints resolves only this network's RPC values. An explicit list replaces the configured list.
func (n Network) Endpoints(overrides ...string) ([]string, error) {
	raw := n.RPC
	if len(overrides) > 0 {
		raw = overrides
	}

	if len(raw) == 0 {
		return nil, errors.New("selected network has no RPC endpoints")
	}

	endpoints := make([]string, 0, len(raw))
	for i, value := range raw {
		field := fmt.Sprintf("rpc[%d]", i)

		resolved, err := expand(field, value)
		if err != nil {
			return nil, err
		}

		if !validRPC(resolved) {
			return nil, fmt.Errorf("%s: expected an HTTP(S) or WebSocket URL", field)
		}

		endpoints = append(endpoints, resolved)
	}

	return endpoints, nil
}

func validRPC(raw string) bool {
	u, err := url.Parse(raw)

	return err == nil && u.Hostname() != "" && u.Fragment == "" &&
		(u.Scheme == "http" || u.Scheme == "https" || u.Scheme == "ws" || u.Scheme == "wss")
}

func expand(field, raw string) (string, error) {
	indices := envPattern.FindAllStringSubmatchIndex(raw, -1)

	var result strings.Builder

	last := 0
	for _, m := range indices {
		chunk := raw[last:m[0]]
		if strings.Contains(chunk, "${") {
			return "", fmt.Errorf("%s: invalid environment reference", field)
		}

		result.WriteString(chunk)

		name := raw[m[2]:m[3]]

		value := os.Getenv(name)
		if value == "" && m[4] >= 0 {
			value = raw[m[4]:m[5]]
		}

		if value == "" {
			return "", fmt.Errorf("%s: set environment variable %s", field, name)
		}

		result.WriteString(value)

		last = m[1]
	}

	if strings.Contains(raw[last:], "${") {
		return "", fmt.Errorf("%s: invalid environment reference", field)
	}

	result.WriteString(raw[last:])

	return result.String(), nil
}

func relativePath(path string) bool {
	clean := filepath.Clean(path)
	return path != "" && filepath.IsLocal(path) && clean != "."
}

func (c *Config) validate() error {
	if c.Version != 1 {
		return errors.New("version: expected schema version 1")
	}

	if !ValidName(c.Project.Name) {
		return errors.New("project.name: expected a project name")
	}

	if _, err := c.Transactions.MaxFee(); err != nil {
		return fmt.Errorf("transactions: %w", err)
	}

	if c.DefaultNetwork != "" {
		if _, ok := c.Networks[c.DefaultNetwork]; !ok {
			return errors.New("default_network: unknown network")
		}
	}

	for _, name := range slices.Sorted(maps.Keys(c.Networks)) {
		n := c.Networks[name]
		if !ValidName(name) || n.ChainID == 0 {
			return errors.New("networks: invalid name or zero chain_id")
		}

		if _, err := n.Transactions.MaxFee(); err != nil {
			return fmt.Errorf("networks.%s.transactions: %w", name, err)
		}

		for i, value := range n.RPC {
			if !strings.Contains(value, "${") && !validRPC(value) {
				return fmt.Errorf("networks.%s.rpc[%d]: invalid RPC URL", name, i)
			}
		}
	}

	outputs := make(map[string]bool)

	for _, name := range slices.Sorted(maps.Keys(c.Contracts)) {
		binding := c.Contracts[name]
		if !ValidName(name) {
			return errors.New("contracts: invalid name")
		}

		if (binding.ABI == "") == (binding.Artifact == "") || !relativePath(binding.Input()) ||
			!strings.EqualFold(filepath.Ext(binding.Input()), ".json") {
			return fmt.Errorf("contracts.%s: expected exactly one project-relative JSON abi or artifact path", name)
		}

		out := filepath.Clean(binding.Output)
		if !token.IsIdentifier(binding.Package) || binding.Package == "_" || !relativePath(binding.Output) || outputs[out] {
			return fmt.Errorf("contracts.%s: invalid Go package or duplicate/invalid output path", name)
		}

		outputs[out] = true
	}

	if !relativePath(c.Deployments.Directory) {
		return errors.New("deployments.directory: expected a project-relative path")
	}

	if c.Storage != nil && ((c.Storage.Driver != "postgres" && c.Storage.Driver != "mysql") || c.Storage.DSN == "") {
		return errors.New("storage: postgres or mysql driver and dsn required")
	}

	for _, name := range slices.Sorted(maps.Keys(c.Indexers)) {
		idx := c.Indexers[name]
		if err := c.validateIndexer(name, idx); err != nil {
			return err
		}
	}

	return nil
}

func (c *Config) validateIndexer(name string, idx Indexer) error {
	if !ValidName(name) {
		return errors.New("indexers: invalid name")
	}

	if _, _, err := c.Network(idx.Network); err != nil {
		return fmt.Errorf("indexers.%s.network: %w", name, err)
	}

	switch idx.Finality {
	case "", "finalized", "safe":
		if idx.Confirmations != 0 || idx.RollbackRetention != 0 {
			return fmt.Errorf("indexers.%s: unexpected finality settings", name)
		}
	case "confirmations":
		if idx.Confirmations == 0 || idx.RollbackRetention != 0 {
			return fmt.Errorf("indexers.%s: invalid confirmation depth", name)
		}
	case "optimistic":
		if idx.RollbackRetention == 0 || idx.Confirmations != 0 {
			return fmt.Errorf("indexers.%s: invalid rollback retention", name)
		}
	default:
		return fmt.Errorf("indexers.%s.finality: unknown policy", name)
	}

	if idx.PollInterval != "" {
		d, err := time.ParseDuration(idx.PollInterval)
		if err != nil || d <= 0 {
			return fmt.Errorf("indexers.%s.poll_interval: expected a positive duration", name)
		}
	}

	b := idx.Backfill
	if b.Workers < 0 || b.Workers > 32 || b.BlockRange < 0 || b.BlockRange > 512 ||
		b.BlockRange > 0 && (idx.Finality == "optimistic" || idx.Finality == "confirmations") ||
		idx.RetryAttempts < 0 || idx.RetryAttempts > 10 || len(idx.Sources) == 0 {
		return fmt.Errorf("indexers.%s: invalid backfill/retry settings or no sources", name)
	}

	for _, source := range idx.Sources {
		if source.Deployment != "" {
			if !ValidName(source.Deployment) || source.Address != "" || source.Contract != "" {
				return fmt.Errorf("indexers.%s.sources: invalid deployment reference", name)
			}
		} else if _, ok := c.Contracts[source.Contract]; !ok || !common.IsHexAddress(source.Address) || common.HexToAddress(source.Address) == (common.Address{}) || source.StartBlock == nil {
			return fmt.Errorf("indexers.%s.sources: explicit sources require a contract, address and starting block", name)
		}
	}

	return nil
}
