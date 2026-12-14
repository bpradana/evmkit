package tokens

import (
	"math/big"
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/ethereum/go-ethereum/common"
)

func TestERC721ReadAndIDValidation(t *testing.T) {
	fake := new(evmtest.FakeRPC)
	fake.On("eth_chainId").Return("0x1")
	fake.On("eth_call").Return("0x0000000000000000000000000000000000000000000000000000000000000011")

	c, err := evmkit.Dial(t.Context(), "http://mock.invalid", evmkit.WithTransport(fake))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = c.Close()
	})

	a := common.HexToAddress("0x123")
	erc721 := ERC721(c, a)

	owner, err := erc721.OwnerOf(t.Context(), big.NewInt(1))
	if err != nil || owner != common.HexToAddress("0x11") {
		t.Fatalf("owner = %s, %v", owner, err)
	}

	if _, err = erc721.TokenURI(t.Context(), nil); err == nil {
		t.Fatal("nil token id accepted")
	}

	if err = erc721.WithWallet(c.WithSigner(nil)).Approve(t.Context(), owner, nil).Err(); err == nil {
		t.Fatal("nil ERC-721 token id accepted")
	}
}
