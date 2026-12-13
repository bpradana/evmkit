package evmkit

import (
	"errors"
	"testing"
)

func TestParseAddress(t *testing.T) {
	const checksummed = "0x5aAeb6053F3E94C9b9A09f33669435E7Ef1BeAed"
	for _, value := range []string{checksummed, "5aaeb6053f3e94c9b9a09f33669435e7ef1beaed", "0X5AAEB6053F3E94C9B9A09F33669435E7EF1BEAED"} {
		addr, err := ParseAddress(value)
		if err != nil || addr.Hex() != checksummed {
			t.Errorf("ParseAddress(%q) = %s, %v", value, addr.Hex(), err)
		}
	}

	for _, value := range []string{"", "0x12", "0X5aAeb6053F3E94C9b9A09f33669435E7Ef1BeAEd", "0x5aAeb6053F3E94C9b9A09f33669435E7Ef1BeAez", " " + checksummed} {
		if _, err := ParseAddress(value); !errors.Is(err, ErrInvalidAddress) {
			t.Errorf("ParseAddress(%q) = %v", value, err)
		}
	}
}

func TestMustAddressPanicsOnInvalidInput(t *testing.T) {
	defer func() {
		err, _ := recover().(error)
		if !errors.Is(err, ErrInvalidAddress) {
			t.Fatalf("panic = %v", err)
		}
	}()

	MustAddress("bad")
}
