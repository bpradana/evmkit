package deployment

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/ethereum/go-ethereum/common"
)

// FoundryDeployment is a creation claim from a broadcast artifact. Verify it against the chain before saving.
type FoundryDeployment struct {
	Name    string
	Address common.Address
	Hash    common.Hash
	Kind    string
}

// ReadFoundry extracts complete CREATE and CREATE2 claims from a Foundry broadcast.
func ReadFoundry(input io.Reader) ([]FoundryDeployment, error) {
	const limit = 16 << 20

	raw, err := io.ReadAll(io.LimitReader(input, limit+1))
	if err != nil {
		return nil, err
	}

	if len(raw) > limit {
		return nil, errors.New("deployment: Foundry broadcast exceeds 16 MiB")
	}

	if err := uniqueJSON(json.NewDecoder(bytes.NewReader(raw)), 0); err != nil {
		return nil, err
	}

	var broadcast struct {
		Transactions []struct {
			Kind    string         `json:"transactionType"`
			Name    string         `json:"contractName"`
			Address common.Address `json:"contractAddress"`
			Hash    common.Hash    `json:"hash"`
		} `json:"transactions"`
	}
	if err := json.Unmarshal(raw, &broadcast); err != nil {
		return nil, err
	}

	var out []FoundryDeployment

	seen := map[string]bool{}

	for _, t := range broadcast.Transactions {
		kind := strings.ToUpper(t.Kind)
		if kind != "CREATE" && kind != "CREATE2" {
			continue
		}

		if !identifier.MatchString(t.Name) || t.Address == (common.Address{}) || t.Hash == (common.Hash{}) {
			return nil, errors.New("deployment: Foundry creation is incomplete")
		}

		if seen[t.Name] {
			return nil, fmt.Errorf("deployment: repeated Foundry contract %q; import with distinct aliases", t.Name)
		}

		seen[t.Name] = true
		out = append(out, FoundryDeployment{
			Name:    t.Name,
			Address: t.Address,
			Hash:    t.Hash,
			Kind:    kind,
		})
	}

	if len(out) == 0 {
		return nil, errors.New("deployment: no complete creations found in Foundry broadcast")
	}

	return out, nil
}
