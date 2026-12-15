// Package units converts decimal amounts to and from integer base units.
package units

import (
	"fmt"
	"math/big"
	"strings"
)

// Parse converts a plain decimal amount to base units without rounding.
func Parse(amount string, decimals uint8) (*big.Int, error) {
	value, negative := strings.CutPrefix(amount, "-")

	whole, fraction, _ := strings.Cut(value, ".")
	if whole == "" && fraction == "" || strings.ContainsFunc(whole+fraction, func(r rune) bool {
		return r < '0' || r > '9'
	}) {
		return nil, fmt.Errorf("units: invalid decimal amount %q", amount)
	}

	fraction = strings.TrimRight(fraction, "0")
	if len(fraction) > int(decimals) {
		return nil, fmt.Errorf("units: %q exceeds %d decimals", amount, decimals)
	}

	n, _ := new(big.Int).SetString(whole+fraction+strings.Repeat("0", int(decimals)-len(fraction)), 10)
	if n == nil {
		n = new(big.Int)
	}

	if negative {
		n.Neg(n)
	}

	return n, nil
}

// ParseEther parses a decimal ETH amount into wei without rounding.
func ParseEther(amount string) (*big.Int, error) {
	return Parse(amount, 18)
}

// ParseGwei parses a decimal gwei amount into wei without rounding.
func ParseGwei(amount string) (*big.Int, error) {
	return Parse(amount, 9)
}

// Ether parses a fixed decimal ETH amount and panics on invalid input.
// Use ParseEther for values supplied at runtime.
func Ether(amount string) *big.Int {
	n, err := ParseEther(amount)
	if err != nil {
		panic(err)
	}

	return n
}

// Gwei converts a whole number of gwei to wei.
func Gwei(amount int64) *big.Int {
	return new(big.Int).Mul(big.NewInt(amount), big.NewInt(1_000_000_000))
}

// FormatUnits formats base units without rounding or trailing fractional zeros.
func FormatUnits(amount *big.Int, decimals uint8) string {
	if amount == nil || amount.Sign() == 0 {
		return "0"
	}

	if decimals == 0 {
		return amount.String()
	}

	s := new(big.Int).Abs(amount).String()

	d := int(decimals)
	if len(s) <= d {
		s = strings.Repeat("0", d-len(s)+1) + s
	}

	dot := len(s) - d
	fraction := strings.TrimRight(s[dot:], "0")

	result := s[:dot]
	if fraction != "" {
		result += "." + fraction
	}

	if amount.Sign() < 0 {
		result = "-" + result
	}

	return result
}

// FormatEther formats wei as a decimal ETH amount.
func FormatEther(amount *big.Int) string {
	return FormatUnits(amount, 18)
}
