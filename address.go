package evmkit

import (
	"fmt"
	"strings"

	"github.com/ethereum/go-ethereum/common"
)

// ParseAddress parses a hex address and verifies any mixed-case EIP-55 checksum.
func ParseAddress(s string) (common.Address, error) {
	if !common.IsHexAddress(s) {
		return common.Address{}, fmt.Errorf("%w: expected 40 hexadecimal digits", ErrInvalidAddress)
	}

	raw := s
	if strings.HasPrefix(strings.ToLower(raw), "0x") {
		raw = raw[2:]
	}

	addr := common.HexToAddress(raw)
	if raw != strings.ToLower(raw) && raw != strings.ToUpper(raw) && raw != addr.Hex()[2:] {
		return common.Address{}, fmt.Errorf("%w: incorrect EIP-55 checksum", ErrInvalidAddress)
	}

	return addr, nil
}

// MustAddress parses a fixed address and panics on invalid input.
func MustAddress(s string) common.Address {
	addr, err := ParseAddress(s)
	if err != nil {
		panic(err)
	}

	return addr
}
