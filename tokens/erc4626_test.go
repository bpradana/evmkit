package tokens

import (
	"context"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
)

func TestERC4626ReadsAssetQuotesAndLimits(t *testing.T) {
	underlying := common.HexToAddress("0x1111")
	address := common.HexToAddress("0x22")
	owner := common.HexToAddress("0x33")
	amount, result := big.NewInt(15), big.NewInt(27)
	client, fake := tokenRPC(t, addressWord(underlying), uintWord(result))
	vault := NewERC4626(client, address)

	asset, err := vault.Asset(t.Context())
	if err != nil || asset != underlying {
		t.Fatalf("asset = %s, error = %v", asset, err)
	}

	assertTokenRead(t, fake, address, "asset()")

	total, err := vault.TotalAssets(t.Context())
	if err != nil || total.Cmp(result) != 0 {
		t.Fatalf("total assets = %v, error = %v", total, err)
	}

	assertTokenRead(t, fake, address, "totalAssets()")

	for signature, quote := range map[string]func(context.Context, *big.Int) (*big.Int, error){
		"convertToShares(uint256)": vault.ConvertToShares,
		"convertToAssets(uint256)": vault.ConvertToAssets,
		"previewDeposit(uint256)":  vault.PreviewDeposit,
		"previewMint(uint256)":     vault.PreviewMint,
		"previewWithdraw(uint256)": vault.PreviewWithdraw,
		"previewRedeem(uint256)":   vault.PreviewRedeem,
	} {
		t.Run(signature, func(t *testing.T) {
			value, err := quote(t.Context(), amount)
			if err != nil || value.Cmp(result) != 0 {
				t.Fatalf("quote = %v, error = %v", value, err)
			}

			assertTokenRead(t, fake, address, signature, uintWord(amount))

			before := len(fake.Requests())
			if _, err := quote(t.Context(), big.NewInt(-1)); err == nil || len(fake.Requests()) != before {
				t.Fatal("negative quote input was not rejected before RPC")
			}
		})
	}

	for signature, limit := range map[string]func(context.Context, common.Address) (*big.Int, error){
		"maxDeposit(address)":  vault.MaxDeposit,
		"maxMint(address)":     vault.MaxMint,
		"maxWithdraw(address)": vault.MaxWithdraw,
		"maxRedeem(address)":   vault.MaxRedeem,
	} {
		t.Run(signature, func(t *testing.T) {
			value, err := limit(t.Context(), owner)
			if err != nil || value.Cmp(result) != 0 {
				t.Fatalf("limit = %v, error = %v", value, err)
			}

			assertTokenRead(t, fake, address, signature, addressWord(owner))
		})
	}

	if _, err := vault.BalanceOf(t.Context(), owner); err != nil {
		t.Fatal(err)
	}

	assertTokenRead(t, fake, address, "balanceOf(address)", addressWord(owner))
}

func TestERC4626WritesInAssetAndShareUnits(t *testing.T) {
	client, signer := dryRunTokenSigner(t)
	address, receiver, owner := common.HexToAddress("0x1111"), common.HexToAddress("0x22"), common.HexToAddress("0x33")
	assets, shares, zero := big.NewInt(125), big.NewInt(87), new(big.Int)
	w := NewERC4626(client, address).WithWallet(client.WithSigner(signer))

	pending1, err := w.Deposit(t.Context(), assets, receiver)
	if err != nil {
		t.Fatal(err)
	}

	assertTokenTx(t, signer, pending1, address, zero,
		"deposit(uint256,address)", uintWord(assets), addressWord(receiver))

	pending2, err := w.Mint(t.Context(), shares, receiver)
	if err != nil {
		t.Fatal(err)
	}

	assertTokenTx(t, signer, pending2, address, zero,
		"mint(uint256,address)", uintWord(shares), addressWord(receiver))

	pending3, err := w.Withdraw(t.Context(), assets, receiver, owner)
	if err != nil {
		t.Fatal(err)
	}

	assertTokenTx(t, signer, pending3, address, zero,
		"withdraw(uint256,address,address)", uintWord(assets), addressWord(receiver), addressWord(owner))

	pending4, err := w.Redeem(t.Context(), shares, receiver, owner)
	if err != nil {
		t.Fatal(err)
	}

	assertTokenTx(t, signer, pending4, address, zero,
		"redeem(uint256,address,address)", uintWord(shares), addressWord(receiver), addressWord(owner))

	pending5, err := w.Shares().Approve(t.Context(), receiver, shares)
	if err != nil {
		t.Fatal(err)
	}

	assertTokenTx(t, signer, pending5, address, zero,
		"approve(address,uint256)", addressWord(receiver), uintWord(shares))

	previous := signer.latest

	if _, err := w.Redeem(t.Context(), nil, receiver, owner); err == nil {
		t.Fatal("accepted nil share amount")
	}

	if signer.latest != previous {
		t.Fatal("invalid share amount reached the signer")
	}
}
