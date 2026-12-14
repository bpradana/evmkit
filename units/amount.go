package units

import (
	"errors"
	"math/big"
)

// ErrIncompatibleAmount reports that two amounts have different units.
var ErrIncompatibleAmount = errors.New("units: amount decimals or symbols differ")

// Amount holds an integer balance and the metadata used to display it.
// A nil Value represents zero. Treat Value as read-only when sharing an Amount.
type Amount struct {
	Value    *big.Int
	Decimals uint8
	Symbol   string
}

// String formats the whole and fractional units followed by the symbol.
func (a Amount) String() string {
	text := FormatUnits(a.Value, a.Decimals)
	if a.Symbol == "" {
		return text
	}

	return text + " " + a.Symbol
}

// Add returns a new amount in the same units without modifying either operand.
// A matching symbol and precision alone cannot establish contract identity.
func (a Amount) Add(b Amount) (Amount, error) {
	if a.Decimals != b.Decimals || a.Symbol != b.Symbol {
		return Amount{}, ErrIncompatibleAmount
	}

	total := new(big.Int)
	if a.Value != nil {
		total.Set(a.Value)
	}

	if b.Value != nil {
		total.Add(total, b.Value)
	}

	return Amount{
		Value:    total,
		Decimals: a.Decimals,
		Symbol:   a.Symbol,
	}, nil
}
