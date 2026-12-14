package evmtest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/bpradana/evmkit"
)

type forkCache struct {
	upstream  string
	directory string
	offline   bool
	transport evmkit.Transport
}

func startForkCache(cfg AnvilConfig) (string, func() error, error) {
	if cfg.ForkBlock == nil {
		return "", nil, errors.New("evmtest: fork cache requires a pinned block")
	}

	upstream, err := url.Parse(cfg.ForkURL)
	if err != nil || upstream.Host == "" || upstream.Scheme != "http" && upstream.Scheme != "https" {
		return "", nil, errors.New("evmtest: fork cache requires an HTTP(S) upstream URL")
	}

	digest := sha256.Sum256([]byte(cfg.ForkURL))
	dir := filepath.Join(cfg.ForkCacheDir, hex.EncodeToString(digest[:]), strconv.FormatUint(*cfg.ForkBlock, 10))

	if !cfg.ForkOffline {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", nil, err
		}
	}

	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}

	server := &http.Server{
		Handler: &forkCache{
			upstream:  cfg.ForkURL,
			directory: dir,
			offline:   cfg.ForkOffline,
			transport: captureHTTP{},
		},
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		_ = server.Serve(listener)
	}()

	return "http://" + listener.Addr().String(), server.Close, nil
}

func (c *forkCache) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}

	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
	if err != nil {
		http.Error(w, "invalid RPC request", http.StatusBadRequest)
		return
	}

	messages, batch, err := rpcMessages(raw)
	if err != nil || len(messages) == 0 {
		http.Error(w, "invalid RPC request", http.StatusBadRequest)
		return
	}

	replies := make([]map[string]any, 0, len(messages))
	for _, message := range messages {
		replies = append(replies, c.reply(r, message))
	}

	w.Header().Set("Content-Type", "application/json")

	encoder := json.NewEncoder(w)
	if batch {
		_ = encoder.Encode(replies)
		return
	}

	_ = encoder.Encode(replies[0])
}

func (c *forkCache) reply(r *http.Request, request map[string]any) map[string]any {
	id := request["id"]

	failure := func(code int, message string) map[string]any {
		return map[string]any{
			"jsonrpc": "2.0",
			"id":      id,
			"error": &RPCFailure{
				Code:    code,
				Message: message,
			},
		}
	}

	method, _ := request["method"].(string)
	if !forkReadMethod(method) {
		return failure(-32601, "fork cache only supports state reads")
	}

	request["id"] = 1

	body, err := json.Marshal(request)
	if err != nil {
		return failure(-32600, "invalid fork RPC request")
	}

	digest := sha256.Sum256(body)
	path := filepath.Join(c.directory, hex.EncodeToString(digest[:])+".json")

	data, err := os.ReadFile(path)
	cacheMiss := errors.Is(err, os.ErrNotExist)

	switch {
	case err == nil:
	case !cacheMiss:
		return failure(-32000, "cannot read fork cache entry")
	case c.offline:
		return failure(-32000, "offline fork cache miss for "+method)
	default:
		data, err = c.transport.RoundTrip(r.Context(), c.upstream, body)
		if err != nil {
			return failure(-32000, "upstream fork RPC unavailable")
		}
	}

	messages, batch, err := rpcMessages(data)
	if err != nil || batch || len(messages) != 1 || messages[0] == nil {
		return failure(-32000, "invalid upstream fork RPC response")
	}

	result := messages[0]
	if _, ok := result["result"]; ok && cacheMiss && !c.offline {
		if err := storeForkEntry(path, data); err != nil {
			return failure(-32000, "cannot save fork cache entry")
		}
	}

	result["id"] = id

	return result
}

func forkReadMethod(method string) bool {
	return strings.HasPrefix(method, "eth_get") || strings.HasPrefix(method, "net_") ||
		method == "eth_chainId" || method == "eth_blockNumber" || method == "eth_call" ||
		method == "eth_feeHistory" || method == "eth_gasPrice" || method == "eth_maxPriorityFeePerGas" ||
		method == "web3_clientVersion"
}

func storeForkEntry(path string, data []byte) error {
	if previous, err := os.ReadFile(path); err == nil && bytes.Equal(previous, data) {
		return nil
	}

	file, err := os.CreateTemp(filepath.Dir(path), ".rpc-*.json")
	if err != nil {
		return err
	}
	defer func() {
		_ = os.Remove(file.Name())
	}()

	_, err = file.Write(data)
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}

	if err := os.Rename(file.Name(), path); err != nil {
		return fmt.Errorf("save fork state: %w", err)
	}

	return nil
}
