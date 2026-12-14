package units

import (
	"errors"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
)

// ErrIncompatibleAmount reports that amounts have different assets or precision.
var ErrIncompatibleAmount = errors.New("units: incompatible assets or decimals")

// Token describes the asset and precision used to parse a decimal amount.
// Use a zero address for native currency and supply the chain ID when known.
type Token struct {
	Address  common.Address
	ChainID  uint64
	Decimals uint8
	Symbol   string
}

// Amount holds signed base units and the token metadata. A nil Value represents
// zero. Treat Value as read-only when sharing an Amount.
type Amount struct {
	Value    *big.Int
	Token    common.Address
	ChainID  uint64
	Decimals uint8
	Symbol   string
}

// ParseAmount converts decimal text into exact base units for token.
func ParseAmount(text string, token Token) (Amount, error) {
	value, err := Parse(text, token.Decimals)
	if err != nil {
		return Amount{}, err
	}

	return Amount{
		Value:    value,
		Token:    token.Address,
		ChainID:  token.ChainID,
		Decimals: token.Decimals,
		Symbol:   token.Symbol,
	}, nil
}

// String formats the whole and fractional units followed by the symbol.
func (a Amount) String() string {
	text := FormatUnits(a.Value, a.Decimals)
	if a.Symbol == "" {
		return text
	}

	return text + " " + a.Symbol
}

// Add returns a new amount without modifying either operand.
func (a Amount) Add(b Amount) (Amount, error) {
	if !a.compatible(b) {
		return Amount{}, ErrIncompatibleAmount
	}

	a.Value = new(big.Int).Add(a.value(), b.value())

	return a, nil
}

// Sub subtracts b without modifying either operand. The result may be negative.
func (a Amount) Sub(b Amount) (Amount, error) {
	if !a.compatible(b) {
		return Amount{}, ErrIncompatibleAmount
	}

	a.Value = new(big.Int).Sub(a.value(), b.value())

	return a, nil
}

// Cmp reports -1, 0, or +1 when comparing two compatible amounts.
func (a Amount) Cmp(b Amount) (int, error) {
	if !a.compatible(b) {
		return 0, ErrIncompatibleAmount
	}

	return a.value().Cmp(b.value()), nil
}

// IsZero reports whether the amount is zero, including an unset Value.
func (a Amount) IsZero() bool {
	return a.Value == nil || a.Value.Sign() == 0
}

func (a Amount) compatible(b Amount) bool {
	if a.Token != b.Token || a.ChainID != b.ChainID || a.Decimals != b.Decimals {
		return false
	}

	// Keep the symbol check for native amounts and legacy unbound amounts.
	return a.Token != (common.Address{}) || a.Symbol == b.Symbol
}

func (a Amount) value() *big.Int {
	if a.Value == nil {
		return new(big.Int)
	}

	return a.Value
}
