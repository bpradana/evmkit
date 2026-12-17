package explain

import (
	"context"
	"math/big"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/tokens"
	"github.com/bpradana/evmkit/units"
	"github.com/ethereum/go-ethereum/common"
)

func (r *Result) describeTokenMetadata(ctx context.Context, client *evmkit.Client) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	names := make(map[common.Address]*AssetMetadata)

	for i := range r.Movements {
		m := &r.Movements[i]
		if m.Kind != "erc20" || m.Token == nil {
			continue
		}

		info, ok := names[*m.Token]
		if !ok && len(names) < 16 && ctx.Err() == nil {
			info = tokenMetadata(ctx, client, *m.Token)
			names[*m.Token] = info
		}

		if info == nil {
			r.note("Some ERC-20 metadata was unavailable or exceeded the lookup budget.")
			continue
		}

		m.Metadata = info
		if info.Decimals != nil {
			amount, ok := new(big.Int).SetString(m.Amount, 10)
			if ok {
				m.FormattedAmount = units.FormatUnits(amount, *info.Decimals)
			}
		}
	}
}

func tokenMetadata(ctx context.Context, client *evmkit.Client, address common.Address) *AssetMetadata {
	token := tokens.NewERC20(client, address)
	m := AssetMetadata{
		Source: "current_token_calls",
	}

	symbol, err := token.Symbol(ctx)
	if err == nil && len(symbol) <= 128 && utf8.ValidString(symbol) && strings.IndexFunc(symbol, unicode.IsControl) < 0 {
		m.Symbol = symbol
	}

	decimals, err := token.Decimals(ctx)
	if err == nil {
		m.Decimals = &decimals
	}

	if m.Symbol == "" && m.Decimals == nil {
		return nil
	}

	return &m
}
