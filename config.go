package evmkit

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"math/big"
	"math/rand/v2"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/bpradana/evmkit/chains"
)

// GasConfig configures automatic fees and optional replacement bumps.
type GasConfig struct {
	Strategy string  `json:"strategy" yaml:"strategy" env:"EVM_GAS_STRATEGY"`
	MaxFee   string  `json:"max_fee" yaml:"max_fee" env:"EVM_GAS_MAX_FEE"`
	FeeBump  float64 `json:"fee_bump" yaml:"fee_bump" env:"EVM_GAS_FEE_BUMP"`
	MaxBumps int     `json:"max_bumps" yaml:"max_bumps" env:"EVM_GAS_MAX_BUMPS"`
}

// Config holds serializable client settings. Zero values use defaults unless
// an explicit functional option or environment variable supplies that value.
type Config struct {
	ChainID        uint64        `json:"chain_id" yaml:"chain_id" env:"EVM_CHAIN_ID"`
	RPC            []string      `json:"rpc" yaml:"rpc" env:"EVM_RPC"`
	WebSocket      string        `json:"ws" yaml:"ws" env:"EVM_WS"`
	Routing        string        `json:"routing" yaml:"routing" env:"EVM_ROUTING"`
	Timeout        time.Duration `json:"timeout" yaml:"timeout" env:"EVM_TIMEOUT"`
	MaxRetries     int           `json:"max_retries" yaml:"max_retries" env:"EVM_MAX_RETRIES"`
	RateLimit      float64       `json:"rate_limit" yaml:"rate_limit" env:"EVM_RATE_LIMIT"`
	RPCConcurrency int           `json:"rpc_concurrency" yaml:"rpc_concurrency"`
	Confirmations  uint64        `json:"confirmations" yaml:"confirmations" env:"EVM_CONFIRMATIONS"`
	Gas            GasConfig     `json:"gas" yaml:"gas"`
	Simulate       *bool         `json:"simulate" yaml:"simulate" env:"EVM_SIMULATE"`
	Journal        string        `json:"journal" yaml:"journal" env:"EVM_JOURNAL"`
	Mode           string        `json:"mode" yaml:"mode" env:"EVM_MODE"`
	RevertTrace    bool          `json:"revert_trace" yaml:"revert_trace" env:"EVM_REVERT_TRACE"`
	AutoBatch      bool          `json:"auto_batch" yaml:"auto_batch" env:"EVM_AUTO_BATCH"`
	ENSRPC         string        `json:"ens_rpc" yaml:"ens_rpc" env:"EVM_ENS_RPC"`
}

// String summarizes the config with URL credentials, paths and query strings removed.
func (c Config) String() string {
	endpoints := make([]string, len(c.RPC))
	for i, endpoint := range c.RPC {
		endpoints[i] = redactURL(endpoint)
	}

	return fmt.Sprintf("chain=%d rpc=%v ws=%s routing=%s timeout=%s retries=%d rate_limit=%g confirmations=%d mode=%s journal=%s ens_rpc=%s", c.ChainID, endpoints, redactURL(c.WebSocket), c.Routing, c.Timeout, c.MaxRetries, c.RateLimit, c.Confirmations, c.Mode, journalLabel(c.Journal), redactURL(c.ENSRPC))
}

// GoString applies the same redaction when formatting with %#v.
func (c Config) GoString() string {
	return c.String()
}

func journalLabel(s string) string {
	switch s {
	case "", "memory", "custom":
		return s
	}

	return redactURL(s)
}

func redactURL(s string) string {
	if s == "" {
		return ""
	}

	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" {
		return "<redacted>"
	}

	return u.Scheme + "://" + u.Host + "/***"
}

type settings struct {
	Config
	chain     chains.Chain
	prefix    string
	logger    *slog.Logger
	transport Transport
	gas       GasStrategy
	nonce     NonceManager
	journal   Journal
	store     Store
	cache     Cache
	ens       *Client
	outer     []Middleware
	inner     map[string][]Middleware
	backoff   Backoff
	hooks     Hooks
	telemetry []Telemetry
}

// Option sets a client configuration value or dependency.
type Option func(*settings)

// Backoff returns a retry delay for the zero-based attempt.
type Backoff func(attempt int) time.Duration

// ExponentialBackoff returns capped exponential backoff with jitter.
func ExponentialBackoff(base time.Duration) Backoff {
	return func(attempt int) time.Duration {
		if base <= 0 {
			return 0
		}

		factor := time.Duration(1) << min(max(attempt, 0), 10)
		if base > 30*time.Second/factor {
			return 30 * time.Second
		}

		d := base * factor

		return d/2 + rand.N(d/2+1)
	}
}

// WithChain selects a network preset.
func WithChain(chain chains.Chain) Option {
	return func(s *settings) {
		s.chain = chain
		s.ChainID = chain.ID
	}
}

// WithRPC sets RPC URLs in order of preference.
func WithRPC(endpoints ...string) Option {
	return func(s *settings) {
		s.RPC = append([]string{}, endpoints...)
	}
}

// WithWebSocket configures a WebSocket endpoint.
func WithWebSocket(endpoint string) Option {
	return func(s *settings) {
		s.WebSocket = endpoint
	}
}

// WithTimeout sets the timeout for each network attempt.
func WithTimeout(d time.Duration) Option {
	return func(s *settings) {
		s.Timeout = d
	}
}

// WithRetry sets the number and timing of retries for transient failures.
func WithRetry(n int, b Backoff) Option {
	return func(s *settings) {
		s.MaxRetries = n
		if b != nil {
			s.backoff = b
		}
	}
}

// WithRateLimit sets the requests per second per endpoint. Zero disables it.
func WithRateLimit(r float64) Option {
	return func(s *settings) {
		s.RateLimit = r
	}
}

// WithRPCConcurrency bounds simultaneous routed RPC attempts per client.
func WithRPCConcurrency(n int) Option {
	return func(s *settings) {
		s.RPCConcurrency = n
	}
}

// WithConfirmations sets the default confirmation count.
func WithConfirmations(n uint64) Option {
	return func(s *settings) {
		s.Confirmations = n
	}
}

// WithMaxFee caps the wei price per gas unit.
func WithMaxFee(n *big.Int) Option {
	return func(s *settings) {
		if n == nil {
			s.Gas.MaxFee = ""
		} else {
			s.Gas.MaxFee = n.String()
		}
	}
}

// WithFeeBump enables automatic replacements after an underpriced rejection.
func WithFeeBump(percent float64, n int) Option {
	return func(s *settings) {
		s.Gas.FeeBump, s.Gas.MaxBumps = percent, n
	}
}

// WithSimulation controls pre-send simulation.
func WithSimulation(enabled bool) Option {
	return func(s *settings) {
		s.Simulate = &enabled
	}
}

// WithReadOnly disables signing and transaction broadcasts.
func WithReadOnly() Option {
	return func(s *settings) {
		s.Mode = "read_only"
	}
}

// WithDryRun signs wallet transactions after simulation and skips broadcast.
func WithDryRun() Option {
	return func(s *settings) {
		s.Mode = "dry_run"
	}
}

// WithRevertTrace requests a trace when a call reverts.
func WithRevertTrace() Option {
	return func(s *settings) {
		s.RevertTrace = true
	}
}

// WithAutoBatch enables automatic JSON-RPC batching.
func WithAutoBatch() Option {
	return func(s *settings) {
		s.AutoBatch = true
	}
}

// WithENSRPC sets a mainnet RPC URL for ENS.
func WithENSRPC(endpoint string) Option {
	return func(s *settings) {
		s.ENSRPC = endpoint
	}
}

// WithENSResolver uses an existing Ethereum mainnet client for ENS.
func WithENSResolver(c *Client) Option {
	return func(s *settings) {
		s.ens = c
	}
}

// WithLogger enables structured logs.
func WithLogger(l *slog.Logger) Option {
	return func(s *settings) {
		s.logger = l
	}
}

// WithTransport replaces the RPC transport.
func WithTransport(t Transport) Option {
	return func(s *settings) {
		s.transport = t
	}
}

// WithGasStrategy replaces the fee policy.
func WithGasStrategy(g GasStrategy) Option {
	return func(s *settings) {
		s.gas = g
	}
}

// WithNonceManager replaces local nonce allocation.
//
// WithStore provides coordinated nonce and transaction persistence.
func WithNonceManager(m NonceManager) Option {
	return func(s *settings) {
		s.nonce = m
	}
}

// WithJournal installs a legacy transaction journal.
//
// Use WithStore with an atomic transaction store for new deployments.
func WithJournal(j Journal) Option {
	return func(s *settings) {
		s.journal = j
		s.Journal = "custom"
	}
}

// WithStore supplies an atomic transaction store. The caller owns its
// database or other connections. Use WithStore on its own for transaction storage.
func WithStore(store Store) Option {
	return func(s *settings) {
		s.store = store
		s.Journal = "custom"
	}
}

// WithCache installs an immutable response cache.
func WithCache(c Cache) Option {
	return func(s *settings) {
		s.cache = c
	}
}

// WithMiddleware wraps the logical request pipeline in the given order.
func WithMiddleware(mw ...Middleware) Option {
	return func(s *settings) {
		s.outer = append(s.outer, mw...)
	}
}

// WithEndpointMiddleware wraps each attempt to a particular endpoint.
func WithEndpointMiddleware(endpoint string, mw ...Middleware) Option {
	return func(s *settings) {
		s.inner[endpoint] = append(s.inner[endpoint], mw...)
	}
}

// WithTelemetry instruments every endpoint and adds callbacks alongside WithHooks.
func WithTelemetry(t Telemetry) Option {
	return func(s *settings) {
		s.telemetry = append(s.telemetry, t)
	}
}

// WithHooks registers synchronous transaction and endpoint callbacks.
func WithHooks(h Hooks) Option {
	return func(s *settings) {
		s.hooks = h
	}
}

// EnvPrefix replaces EVM_ when NewFromEnv loads settings.
func EnvPrefix(p string) Option {
	return func(s *settings) {
		s.prefix = p
	}
}

// Failover selects ordered endpoint failover.
func Failover() Option {
	return func(s *settings) {
		s.Routing = "failover"
	}
}

// RoundRobin rotates the first endpoint used for a request.
func RoundRobin() Option {
	return func(s *settings) {
		s.Routing = "round_robin"
	}
}

// Fastest prefers the endpoint with the lowest observed latency.
func Fastest() Option {
	return func(s *settings) {
		s.Routing = "fastest"
	}
}

// Quorum requires n independent endpoints to agree on a read.
// BlockNumber returns the highest height reached by at least n providers.
func Quorum(n int) Option {
	return func(s *settings) {
		s.Routing = fmt.Sprintf("quorum:%d", n)
	}
}

// Dial connects to endpoint. WithRPC adds fallback providers in preference order.
func Dial(ctx context.Context, endpoint string, opts ...Option) (*Client, error) {
	configure := func(s *settings) {
		s.RPC = append([]string{endpoint}, s.RPC...)
	}

	return New(ctx, append(append([]Option(nil), opts...), configure)...)
}

// New creates a client from functional options.
func New(ctx context.Context, opts ...Option) (*Client, error) {
	return newConfigured(ctx, Config{}, false, opts)
}

// NewFromConfig creates a client from serializable settings and optional overrides.
func NewFromConfig(ctx context.Context, cfg Config, opts ...Option) (*Client, error) {
	return newConfigured(ctx, cfg, false, opts)
}

// NewFromEnv loads environment settings and applies functional overrides.
func NewFromEnv(ctx context.Context, opts ...Option) (*Client, error) {
	return newConfigured(ctx, Config{}, true, opts)
}

func newConfigured(ctx context.Context, cfg Config, env bool, opts []Option) (*Client, error) {
	s := settings{
		Config: cfg,
		prefix: "EVM_",
		inner:  make(map[string][]Middleware),
	}
	if s.Timeout == 0 {
		s.Timeout = 15 * time.Second
	}

	if s.MaxRetries == 0 {
		s.MaxRetries = 3
	}

	s.backoff = ExponentialBackoff(200 * time.Millisecond)
	if s.Routing == "" {
		s.Routing = "failover"
	}

	if s.Mode == "" {
		s.Mode = "live"
	}

	if s.Journal == "" {
		s.Journal = "memory"
	}

	if s.Gas.Strategy == "" {
		s.Gas.Strategy = "auto"
	}

	if s.Simulate == nil {
		enabled := true
		s.Simulate = &enabled
	}

	envErrors := &ConfigError{}

	if env {
		probe := settings{
			prefix: s.prefix,
			inner:  make(map[string][]Middleware),
		}
		for _, opt := range opts {
			opt(&probe)
		}

		s.prefix = probe.prefix
		s.loadEnv(probe.prefix, envErrors)
	}

	_, envConf := os.LookupEnv(s.prefix + "CONFIRMATIONS")
	explicitConfirmations := cfg.Confirmations != 0 || s.Confirmations != 0 || env && envConf
	initialConfirmations := s.Confirmations

	s.Confirmations = math.MaxUint64
	if explicitConfirmations {
		s.Confirmations = initialConfirmations
	}

	for _, opt := range opts {
		opt(&s)
	}

	if s.chain.ID != s.ChainID || s.chain.ID == 0 {
		s.chain = chains.Lookup(s.ChainID)
	}

	if s.RPC == nil {
		s.RPC = s.chain.RPC
	}

	if len(s.RPC) == 0 && s.WebSocket != "" {
		s.RPC = []string{s.WebSocket}
	}

	presetConfirmations := s.Confirmations == math.MaxUint64
	if presetConfirmations {
		s.Confirmations = max(1, s.chain.Confirmations)
	}

	if s.store != nil && (s.journal != nil || s.nonce != nil) {
		return nil, &ConfigError{
			Problems: []string{"WithStore cannot be combined with WithJournal or WithNonceManager"},
		}
	}

	if s.RPCConcurrency == 0 {
		s.RPCConcurrency = 64
	}

	if err := s.validate(envErrors); err != nil {
		return nil, err
	}

	c, err := connect(ctx, s)
	if err == nil && presetConfirmations {
		c.cfg.Confirmations = max(1, c.chain.Confirmations)
	}

	return c, err
}

func (s *settings) loadEnv(prefix string, e *ConfigError) {
	read := func(name string, parse func(string) error) {
		if value, ok := os.LookupEnv(prefix + name); ok {
			if err := parse(value); err != nil {
				e.Problems = append(e.Problems, prefix+name+": invalid value")
			}
		}
	}
	str := func(name string, p *string) {
		read(name, func(v string) error {
			*p = v
			return nil
		})
	}
	num := func(name string, p *uint64) {
		read(name, func(v string) (err error) {
			*p, err = strconv.ParseUint(v, 10, 64)
			return err
		})
	}
	integer := func(name string, p *int) {
		read(name, func(v string) (err error) {
			*p, err = strconv.Atoi(v)
			return err
		})
	}
	decimal := func(name string, p *float64) {
		read(name, func(v string) (err error) {
			*p, err = strconv.ParseFloat(v, 64)
			return err
		})
	}
	boolean := func(name string, p *bool) {
		read(name, func(v string) (err error) {
			*p, err = strconv.ParseBool(v)
			return err
		})
	}

	num("CHAIN_ID", &s.ChainID)
	read("RPC", func(v string) error {
		s.RPC = strings.Split(v, ",")
		for i := range s.RPC {
			s.RPC[i] = strings.TrimSpace(s.RPC[i])
		}

		return nil
	})
	str("WS", &s.WebSocket)
	str("ROUTING", &s.Routing)
	read("TIMEOUT", func(v string) (err error) {
		s.Timeout, err = time.ParseDuration(v)
		return err
	})
	integer("MAX_RETRIES", &s.MaxRetries)
	decimal("RATE_LIMIT", &s.RateLimit)
	num("CONFIRMATIONS", &s.Confirmations)
	str("GAS_STRATEGY", &s.Gas.Strategy)
	str("GAS_MAX_FEE", &s.Gas.MaxFee)
	decimal("GAS_FEE_BUMP", &s.Gas.FeeBump)
	integer("GAS_MAX_BUMPS", &s.Gas.MaxBumps)
	simulate := *s.Simulate
	boolean("SIMULATE", &simulate)
	s.Simulate = &simulate
	str("JOURNAL", &s.Journal)
	str("MODE", &s.Mode)
	boolean("REVERT_TRACE", &s.RevertTrace)
	boolean("AUTO_BATCH", &s.AutoBatch)
	str("ENS_RPC", &s.ENSRPC)
}

func (s settings) validate(e *ConfigError) error {
	check := func(ok bool, problem string) {
		if !ok {
			e.Problems = append(e.Problems, problem)
		}
	}
	endpoint := func(key, raw string, ws bool) {
		u, err := url.Parse(raw)
		check(err == nil && u.Hostname() != "" && (u.Scheme == "ws" || u.Scheme == "wss" || !ws && (u.Scheme == "http" || u.Scheme == "https")), key+": expected a supported RPC URL")
	}

	check(len(s.RPC) > 0, "rpc: provide at least one endpoint")

	unique := make(map[string]bool)

	for i, u := range s.RPC {
		endpoint(fmt.Sprintf("rpc[%d]", i), u, false)
		check(!unique[u], "rpc: duplicate endpoint")
		unique[u] = true
	}

	if s.WebSocket != "" {
		endpoint("ws", s.WebSocket, true)
	}

	if s.ENSRPC != "" {
		endpoint("ens_rpc", s.ENSRPC, false)
	}

	if s.ens != nil {
		check(s.ens.ChainID() == 1, "ens resolver: expected Ethereum mainnet")
	}

	check(s.Timeout > 0, "timeout: must be positive")
	check(s.MaxRetries >= 0, "max_retries: must be nonnegative")
	check(s.RateLimit >= 0 && !math.IsInf(s.RateLimit, 0) && !math.IsNaN(s.RateLimit), "rate_limit: must be finite and nonnegative")
	check(s.RPCConcurrency > 0, "rpc_concurrency: must be positive")
	check(s.Confirmations >= 1, "confirmations: must be >= 1")
	check(s.Mode == "live" || s.Mode == "read_only" || s.Mode == "dry_run", "mode: expected live, read_only, or dry_run")
	check(s.Journal == "memory" || s.journal != nil || s.store != nil, "journal: configure durable stores with WithStore or WithJournal")
	check(s.Gas.Strategy == "auto" || s.gas != nil, "gas.strategy: configure a custom strategy with WithGasStrategy")

	if s.Gas.MaxFee != "" {
		n, ok := new(big.Int).SetString(s.Gas.MaxFee, 10)
		check(ok && n.Sign() > 0, "gas.max_fee: expected positive wei")
	}

	check(s.Gas.MaxBumps >= 0 && s.Gas.FeeBump >= 0 && !math.IsInf(s.Gas.FeeBump, 0) && !math.IsNaN(s.Gas.FeeBump) && (s.Gas.MaxBumps == 0 || s.Gas.FeeBump >= 12.5), "gas.fee_bump: use at least 12.5 percent when enabled")

	switch s.Routing {
	case "failover", "fastest", "round_robin":
	default:
		mode, nStr, _ := strings.Cut(s.Routing, ":")
		n, err := strconv.Atoi(nStr)
		check(mode == "quorum" && err == nil && n >= 2 && n <= len(s.RPC), "routing: expected failover, fastest, round_robin, or quorum:N with enough endpoints")
	}

	if len(e.Problems) > 0 {
		return e
	}

	return nil
}
