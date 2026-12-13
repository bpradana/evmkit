package units

import (
	"math/big"
	"strings"
	"testing"
)

func TestParseAndFormatExactAmounts(t *testing.T) {
	for _, tc := range []struct {
		input    string
		decimals uint8
		wei      string
		want     string
	}{
		{
			"0",
			0,
			"0",
			"0",
		}, {
			"0.001",
			6,
			"1000",
			"0.001",
		}, {
			"-.5",
			8,
			"-50000000",
			"-0.5",
		}, {
			"42.",
			2,
			"4200",
			"42",
		},
		{
			"123.450000",
			3,
			"123450",
			"123.45",
		}, {
			"1.000",
			0,
			"1",
			"1",
		}, {
			".000",
			2,
			"0",
			"0",
		}, {
			"123456789012345678901234567890.1",
			1,
			"1234567890123456789012345678901",
			"123456789012345678901234567890.1",
		},
	} {
		got, err := Parse(tc.input, tc.decimals)
		if err != nil || got.String() != tc.wei {
			t.Errorf("Parse(%q) = %v, %v", tc.input, got, err)
			continue
		}

		if text := FormatUnits(got, tc.decimals); text != tc.want {
			t.Errorf("FormatUnits(%s) = %q, want %q", got, text, tc.want)
		}
	}

	if got := Gwei(30).String(); got != "30000000000" {
		t.Fatalf("Gwei(30) = %s", got)
	}

	if got := FormatEther(Ether("0.1")); got != "0.1" {
		t.Fatalf("FormatEther = %q", got)
	}

	if got := FormatUnits(nil, 18); got != "0" {
		t.Fatalf("nil amount = %q", got)
	}
}

func TestParseRejectsInvalidAndExcessPrecision(t *testing.T) {
	for _, v := range []string{"", "-", ".", "+1", "1e3", " 2", "1,000", "2..1", "0.0001", "１２"} {
		if _, err := Parse(v, 3); err == nil {
			t.Errorf("accepted %q", v)
		}
	}

	tiny, err := Parse("0."+strings.Repeat("0", 254)+"1", 255)
	if err != nil || tiny.Cmp(big.NewInt(1)) != 0 {
		t.Fatalf("255 decimals = %v, %v", tiny, err)
	}
}

func TestEtherPanicsForInvalidConstant(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("invalid Ether amount did not panic")
		}
	}()

	_ = Ether("bad")
}
