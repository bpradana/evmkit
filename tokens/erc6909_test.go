package tokens

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
)

func TestERC6909ReadsBalancesAndPermissions(t *testing.T) {
	client, fake := tokenRPC(t, uintWord(big.NewInt(12)), uintWord(big.NewInt(9)), uintWord(big.NewInt(1)))
	address, owner, spender := common.HexToAddress("0x1111"), common.HexToAddress("0x22"), common.HexToAddress("0x33")
	token := NewERC6909(client, address)
	id := new(big.Int).Lsh(big.NewInt(1), 255)

	if token.Address() != address {
		t.Fatal("wrong token address")
	}

	balance, err := token.BalanceOf(t.Context(), owner, id)
	if err != nil || balance.Uint64() != 12 {
		t.Fatalf("balance = %v, error = %v", balance, err)
	}

	assertTokenRead(t, fake, address, "balanceOf(address,uint256)", addressWord(owner), uintWord(id))

	allowance, err := token.Allowance(t.Context(), owner, spender, id)
	if err != nil || allowance.Uint64() != 9 {
		t.Fatalf("allowance = %v, error = %v", allowance, err)
	}

	assertTokenRead(t, fake, address, "allowance(address,address,uint256)", addressWord(owner), addressWord(spender), uintWord(id))

	operator, err := token.IsOperator(t.Context(), owner, spender)
	if err != nil || !operator {
		t.Fatalf("operator = %v, error = %v", operator, err)
	}

	assertTokenRead(t, fake, address, "isOperator(address,address)", addressWord(owner), addressWord(spender))

	before := len(fake.Requests())

	if _, err := token.BalanceOf(t.Context(), owner, nil); err == nil {
		t.Fatal("accepted nil token ID")
	}

	if _, err := token.Allowance(t.Context(), owner, spender, big.NewInt(-1)); err == nil {
		t.Fatal("accepted negative token ID")
	}

	if len(fake.Requests()) != before {
		t.Fatal("invalid token IDs reached the RPC")
	}
}

func TestERC6909WritesTransfersAndPermissions(t *testing.T) {
	client, signer := dryRunTokenSigner(t)
	address, from, to := common.HexToAddress("0x1111"), common.HexToAddress("0x22"), common.HexToAddress("0x33")
	writer := NewERC6909(client, address).WithWallet(client.WithSigner(signer))
	id, amount, zero := new(big.Int).Lsh(big.NewInt(1), 255), big.NewInt(5), new(big.Int)

	pending1, err := writer.Transfer(t.Context(), to, id, amount)
	if err != nil {
		t.Fatal(err)
	}

	assertTokenTx(t, signer, pending1, address, zero,
		"transfer(address,uint256,uint256)", addressWord(to), uintWord(id), uintWord(amount))

	pending2, err := writer.TransferFrom(t.Context(), from, to, id, amount)
	if err != nil {
		t.Fatal(err)
	}

	assertTokenTx(t, signer, pending2, address, zero,
		"transferFrom(address,address,uint256,uint256)", addressWord(from), addressWord(to), uintWord(id), uintWord(amount))

	pending3, err := writer.Approve(t.Context(), to, id, zero)
	if err != nil {
		t.Fatal(err)
	}

	assertTokenTx(t, signer, pending3, address, zero,
		"approve(address,uint256,uint256)", addressWord(to), uintWord(id), uintWord(zero))

	pending4, err := writer.SetOperator(t.Context(), to, false)
	if err != nil {
		t.Fatal(err)
	}

	assertTokenTx(t, signer, pending4, address, zero,
		"setOperator(address,bool)", addressWord(to), common.Hash{})

	previous := signer.latest
	oversize := new(big.Int).Lsh(big.NewInt(1), 256)

	if _, err := writer.Transfer(t.Context(), to, oversize, amount); err == nil {
		t.Fatal("accepted oversized token ID")
	}

	if _, err := writer.TransferFrom(t.Context(), from, to, id, big.NewInt(-1)); err == nil {
		t.Fatal("accepted negative transfer amount")
	}

	if signer.latest != previous {
		t.Fatal("invalid writes reached the signer")
	}
}
