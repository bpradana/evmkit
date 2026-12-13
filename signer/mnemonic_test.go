package signer

import (
	"testing"

	"github.com/ethereum/go-ethereum/common"
)

func TestMnemonicDerivesEthereumBIP44Vectors(t *testing.T) {
	const phrase = "test test test test test test test test test test test junk"
	for _, tc := range []struct {
		index uint32
		want  string
	}{
		{
			0,
			"0xf39Fd6e51aad88F6F4ce6aB8827279cffFb92266",
		}, {
			1,
			"0x70997970C51812dc3A010C7d01b50e0d17dc79C8",
		},
	} {
		s, err := Mnemonic(phrase, "", 0, tc.index)
		if err != nil || s.Address() != common.HexToAddress(tc.want) {
			t.Fatalf("index %d signer = %v, %v", tc.index, s, err)
		}
	}

	base, err := Mnemonic(phrase, "", 0, 0)
	if err != nil {
		t.Fatal(err)
	}

	extra, err := Mnemonic(phrase, "extra security", 0, 0)
	if err != nil || base.Address() == extra.Address() {
		t.Fatalf("passphrase ignored: %v, %v", extra, err)
	}

	if _, err := Mnemonic(phrase, "", 1<<31, 0); err == nil {
		t.Fatal("accepted invalid account index")
	}

	if _, err := Mnemonic("test test test test test test test test test test test test", "", 0, 0); err == nil {
		t.Fatal("accepted wrong checksum")
	}
}
