package evmkit_test

import (
	"context"
	"errors"
	"math/big"
	"testing"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto/kzg4844"
	"github.com/holiman/uint256"
)

func TestTypedSetCodeTransaction(t *testing.T) {
	chain := evmtest.New(t)
	c := chain.Client()
	authority := c.WithSigner(chain.Account("alice"))
	relayer := c.WithSigner(chain.Account("bob"))
	delegate := chain.Account("carol").Address()

	auth, err := authority.SignSetCodeAuthorization(t.Context(), delegate, 0)
	if err != nil {
		t.Fatal(err)
	}

	signer, err := auth.Authority()
	if err != nil || signer != authority.Address() || auth.ChainID.Uint64() != c.ChainID() {
		t.Fatalf("authority = %s, %v", signer, err)
	}

	tx := types.NewTx(&types.SetCodeTx{
		ChainID:   uint256.NewInt(c.ChainID()),
		Nonce:     0,
		GasTipCap: uint256.NewInt(1_000_000_000),
		GasFeeCap: uint256.NewInt(3_000_000_000),
		Gas:       80_000,
		To:        authority.Address(),
		AuthList:  []types.SetCodeAuthorization{auth},
	})

	pending, pendingErr := relayer.SendTyped(t.Context(), tx, evmkit.Key("relay-delegation"))
	if pendingErr != nil {
		t.Fatal(pendingErr)
	}

	chain.Mine(1)

	receipt, err := pending.Wait(t.Context())
	if err != nil || receipt.Type != types.SetCodeTxType {
		t.Fatalf("set-code receipt = %+v, %v", receipt, err)
	}

	again, againErr := relayer.SendTyped(t.Context(), tx, evmkit.Key("relay-delegation"))
	if againErr != nil {
		t.Fatal(againErr)
	}

	originalHash, _ := pending.Hash()
	if hash, err := again.Hash(); err != nil || hash != originalHash {
		t.Fatalf("keyed typed retry = %s, %v, expected %s", hash, err, originalHash)
	}

	code, err := c.Code(t.Context(), authority.Address())
	if delegateFromCode, ok := types.ParseDelegation(code); err != nil || !ok || delegateFromCode != delegate {
		t.Fatalf("delegation = %x, %v", code, err)
	}

	blob := types.NewTx(&types.BlobTx{
		ChainID:    uint256.NewInt(c.ChainID()),
		Nonce:      1,
		Gas:        21_000,
		To:         common.HexToAddress("0x0123"),
		BlobFeeCap: uint256.NewInt(1),
	})
	if _, err := relayer.SendTyped(t.Context(), blob); err == nil || errors.Is(err, evmkit.ErrWrongChain) {
		t.Fatalf("missing sidecar error = %v", err)
	}
}

func TestTypedBlobTransaction(t *testing.T) {
	chain := evmtest.New(t)
	c := chain.Client()
	wallet := c.WithSigner(chain.Account("alice"))

	var blob kzg4844.Blob

	commitment, err := kzg4844.BlobToCommitment(&blob)
	if err != nil {
		t.Fatal(err)
	}

	proofs, err := kzg4844.ComputeCellProofs(&blob)
	if err != nil {
		t.Fatal(err)
	}

	sidecar := types.NewBlobTxSidecar(types.BlobSidecarVersion1, []kzg4844.Blob{blob}, []kzg4844.Commitment{commitment}, proofs)

	pending, pendingErr := wallet.Send(t.Context(), evmkit.Tx{
		To:          chain.Account("bob").Address(),
		BlobSidecar: sidecar,
	}, evmkit.Key("publish-blob"))
	if pendingErr != nil {
		t.Fatal(pendingErr)
	}

	spedUp, err := pending.SpeedUp(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	fasterHash, _ := spedUp.Hash()

	before, err := c.Transaction(t.Context(), fasterHash)
	if err != nil {
		t.Fatal(err)
	}

	cancelled, err := spedUp.Cancel(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	originalHash, _ := pending.Hash()
	cancelHash, _ := cancelled.Hash()

	if originalHash == fasterHash || fasterHash == cancelHash {
		t.Fatal("replacement reused a signed hash")
	}

	chain.Mine(1)

	receipt, err := pending.Wait(t.Context())
	if !errors.Is(err, evmkit.ErrReplaced) || receipt == nil || receipt.TxHash != cancelHash || receipt.Type != types.BlobTxType || receipt.BlobGasUsed == 0 {
		t.Fatalf("blob cancellation receipt = %v, %v", receipt, err)
	}

	after, err := c.Transaction(t.Context(), cancelHash)
	if err != nil {
		t.Fatal(err)
	}

	for _, pair := range [][2]*big.Int{
		{before.Transaction.GasTipCap(), after.Transaction.GasTipCap()},
		{before.Transaction.GasFeeCap(), after.Transaction.GasFeeCap()},
		{before.Transaction.BlobGasFeeCap(), after.Transaction.BlobGasFeeCap()},
	} {
		if pair[1].Cmp(new(big.Int).Lsh(pair[0], 1)) < 0 {
			t.Fatalf("replacement fee %s did not double %s", pair[1], pair[0])
		}
	}
}

type legacyParitySigner struct {
	evmkit.Signer
}

func (s legacyParitySigner) SignHash(ctx context.Context, digest common.Hash) ([]byte, error) {
	signature, err := s.Signer.SignHash(ctx, digest)
	if err != nil {
		return nil, err
	}

	signature[64] += 27

	return signature, nil
}

func TestSendAllocatesSetCodeNonceAndChecksAuthorization(t *testing.T) {
	chain := evmtest.New(t)
	client := chain.Client()
	wallet := client.WithSigner(legacyParitySigner{
		Signer: chain.Account("alice"),
	})
	delegate := chain.Account("bob").Address()

	auth, err := wallet.SignPendingSetCodeAuthorization(t.Context(), delegate, true)
	if err != nil || auth.Nonce != 1 || auth.V > 1 {
		t.Fatalf("authorization = %+v, %v", auth, err)
	}

	stale, err := wallet.SignSetCodeAuthorization(t.Context(), delegate, 0)
	if err != nil {
		t.Fatal(err)
	}

	tx := evmkit.Tx{
		To:                wallet.Address(),
		AuthorizationList: []types.SetCodeAuthorization{stale},
	}
	if _, err := wallet.Send(t.Context(), tx); !errors.Is(err, evmkit.ErrNonceMismatch) {
		t.Fatalf("stale authorization returned %v", err)
	}

	tx.AuthorizationList[0] = auth

	pending, pendingErr := wallet.Send(t.Context(), tx, evmkit.Key("delegate"))
	if pendingErr != nil {
		t.Fatal(pendingErr)
	}

	chain.Mine(1)

	receipt, err := pending.Wait(t.Context())
	if err != nil || receipt.Type != types.SetCodeTxType {
		t.Fatalf("set-code receipt = %v, %v", receipt, err)
	}

	code, err := client.Code(t.Context(), wallet.Address())
	if address, ok := types.ParseDelegation(code); err != nil || !ok || address != delegate {
		t.Fatalf("delegation = %x, %v", code, err)
	}

	next, nextErr := wallet.Send(t.Context(), evmkit.Tx{
		To: delegate,
	})
	if nextErr != nil || next.Nonce() != 2 {
		t.Fatalf("follow-up nonce = %d, %v", next.Nonce(), nextErr)
	}
}

func TestDelegateUsesReservedNonceAndStableKey(t *testing.T) {
	chain := evmtest.New(t)
	c := chain.Client()
	wallet := c.WithSigner(chain.Account("alice"))
	delegate := chain.Account("bob").Address()
	tx := evmkit.Tx{
		To: wallet.Address(),
	}

	first, err := wallet.Prepare(t.Context(), tx)
	if err != nil {
		t.Fatal(err)
	}

	nodeNonce, err := c.Nonce(t.Context(), wallet.Address())
	if err != nil || nodeNonce != first.Nonce() {
		t.Fatalf("node nonce after prepare = %d, %v", nodeNonce, err)
	}

	opts := []evmkit.TxOption{evmkit.Delegate(delegate), evmkit.Key("delegate")}

	second, err := wallet.Prepare(t.Context(), tx, opts...)
	if err != nil {
		t.Fatal(err)
	}

	auth := second.SetCodeAuthorizations()
	if second.Nonce() != first.Nonce()+1 || len(auth) != 1 || auth[0].Nonce != second.Nonce()+1 || auth[0].Address != delegate {
		t.Fatalf("reserved nonce = %d, authorization = %+v", second.Nonce(), auth)
	}

	again, err := wallet.Prepare(t.Context(), tx, opts...)
	if err != nil || again.Hash() != second.Hash() {
		t.Fatalf("keyed delegation retry = %v, %v", again, err)
	}

	if _, err := wallet.Prepare(t.Context(), tx, evmkit.Key("delegate"), evmkit.Delegate(common.Address{})); !errors.Is(err, evmkit.ErrKeyReused) {
		t.Fatalf("changed delegation returned %v", err)
	}
}

func TestSetCodeSpeedUpAndDynamicFeeCancellation(t *testing.T) {
	chain := evmtest.New(t)
	c := chain.Client()
	wallet := c.WithSigner(chain.Account("alice"))
	delegate := chain.Account("bob").Address()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	pending, pendingErr := wallet.Send(ctx, evmkit.Tx{
		To: wallet.Address(),
	}, evmkit.Delegate(delegate), evmkit.Key("delegate-then-cancel"))
	if pendingErr != nil {
		t.Fatal(pendingErr)
	}

	faster, err := pending.SpeedUp(ctx)
	if err != nil {
		t.Fatal(err)
	}

	fasterHash, _ := faster.Hash()

	info, err := c.Transaction(ctx, fasterHash)
	if err != nil || info.Transaction.Type() != types.SetCodeTxType || len(info.Transaction.SetCodeAuthorizations()) != 1 {
		t.Fatalf("sped-up authorization = %v, %v", info, err)
	}

	cancelled, err := faster.Cancel(ctx)
	if err != nil {
		t.Fatal(err)
	}

	cancelHash, _ := cancelled.Hash()

	chain.Mine(1)

	receipt, err := pending.Wait(ctx)
	if !errors.Is(err, evmkit.ErrReplaced) || receipt == nil || receipt.TxHash != cancelHash || receipt.Type != types.DynamicFeeTxType {
		t.Fatalf("cancellation = %v, %v", receipt, err)
	}

	code, err := c.Code(ctx, wallet.Address())
	if err != nil || len(code) != 0 {
		t.Fatalf("cancelled authorization changed code: %x, %v", code, err)
	}
}

func TestWalletAutomaticallyBumpsUnderpricedSetCode(t *testing.T) {
	var broadcasts int

	rejectFirst := func(next evmkit.Handler) evmkit.Handler {
		return func(ctx context.Context, request *evmkit.Request) (*evmkit.Response, error) {
			if request.Method == "eth_sendRawTransaction" {
				broadcasts++
				if broadcasts == 1 {
					return nil, evmkit.ErrUnderpriced
				}
			}

			return next(ctx, request)
		}
	}

	chain := evmtest.New(t, evmkit.WithMiddleware(rejectFirst), evmkit.WithFeeBump(20, 1))
	c := chain.Client()
	wallet := c.WithSigner(chain.Account("alice"))
	delegate := chain.Account("bob").Address()

	pending, pendingErr := wallet.Send(t.Context(), evmkit.Tx{
		To: wallet.Address(),
	}, evmkit.Delegate(delegate), evmkit.Key("automatic-bump"))
	if pendingErr != nil || broadcasts != 2 {
		t.Fatalf("submission after %d broadcasts = %v", broadcasts, pendingErr)
	}

	chain.Mine(1)

	receipt, err := pending.Wait(t.Context())
	if err != nil || receipt.Type != types.SetCodeTxType {
		t.Fatalf("replacement receipt = %v, %v", receipt, err)
	}
}

func TestCancelDelegatedAccountEstimatesExecutionGas(t *testing.T) {
	store := &nonceCheckingStore{
		MemoryJournal: evmkit.NewMemoryStore(1337),
	}
	middleware := func(next evmkit.Handler) evmkit.Handler {
		return store.checkNonce(t, next)
	}
	chain := evmtest.New(t, evmkit.WithStore(store), evmkit.WithMiddleware(middleware))
	c := chain.Client()
	ctx := t.Context()
	alice := c.WithSigner(chain.Account("alice"))
	bob := c.WithSigner(chain.Account("bob"))

	// Runtime writes 1 to storage slot zero, costing more than intrinsic gas.
	initcode := common.FromHex("6006600c60003960066000f3600160005500")

	deploy, err := bob.DeployCode(ctx, initcode)
	if err != nil {
		t.Fatal(err)
	}

	chain.Mine(1)

	deployed, err := deploy.Wait(ctx)
	if err != nil {
		t.Fatal(err)
	}

	delegation, err := alice.Send(ctx, evmkit.Tx{
		To: bob.Address(),
	}, evmkit.Delegate(deployed.ContractAddress))
	if err != nil {
		t.Fatal(err)
	}

	chain.Mine(1)

	if _, err := delegation.Wait(ctx); err != nil {
		t.Fatal(err)
	}

	payment, err := alice.Send(ctx, evmkit.Tx{
		To: bob.Address(),
	})
	if err != nil {
		t.Fatal(err)
	}

	cancelled, err := payment.Cancel(ctx)
	if err != nil {
		t.Fatal(err)
	}

	chain.Mine(1)

	receipt, err := cancelled.Wait(ctx)
	if err != nil || receipt == nil || receipt.GasUsed <= 21_000 || receipt.Status != types.ReceiptStatusSuccessful {
		t.Fatalf("delegated cancellation = %+v, %v", receipt, err)
	}
}
