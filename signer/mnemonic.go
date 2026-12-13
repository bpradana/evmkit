package signer

import (
	"crypto/hmac"
	"crypto/sha512"
	"encoding/binary"
	"errors"
	"math/big"

	"github.com/bpradana/evmkit"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	bip39 "github.com/tyler-smith/go-bip39"
	"golang.org/x/text/unicode/norm"
)

// Mnemonic derives the Ethereum BIP-44 key at m/44'/60'/account'/0/index
// from an English BIP-39 phrase and optional passphrase.
func Mnemonic(phrase, passphrase string, account, index uint32) (evmkit.Signer, error) {
	const hardened = 1 << 31
	if account >= hardened || index >= hardened {
		return nil, errors.New("signer: derivation index must be below 2^31")
	}

	phrase = norm.NFKD.String(phrase)
	if !bip39.IsMnemonicValid(phrase) {
		return nil, errors.New("signer: invalid English BIP-39 phrase or checksum")
	}

	seed := bip39.NewSeed(phrase, norm.NFKD.String(passphrase))
	defer clear(seed)

	mac := hmac.New(sha512.New, []byte("Bitcoin seed"))
	_, _ = mac.Write(seed)

	master := mac.Sum(nil)
	defer clear(master)

	key, chain := master[:32], master[32:]
	curve := crypto.S256().Params().N

	for _, child := range []uint32{44 + hardened, 60 + hardened, account + hardened, 0, index} {
		old := new(big.Int).SetBytes(key)
		if old.Sign() == 0 || old.Cmp(curve) >= 0 {
			return nil, errors.New("signer: invalid BIP-32 key")
		}

		mac = hmac.New(sha512.New, chain)
		if child >= hardened {
			_, _ = mac.Write([]byte{0})
			_, _ = mac.Write(key)
		} else {
			private, err := crypto.ToECDSA(key)
			if err != nil {
				return nil, errors.New("signer: invalid BIP-32 key")
			}

			_, _ = mac.Write(crypto.CompressPubkey(&private.PublicKey))
		}

		var encoded [4]byte
		binary.BigEndian.PutUint32(encoded[:], child)
		_, _ = mac.Write(encoded[:])
		digest := mac.Sum(nil)

		left := new(big.Int).SetBytes(digest[:32])
		if left.Cmp(curve) >= 0 {
			clear(digest)
			return nil, errors.New("signer: invalid BIP-32 child")
		}

		left.Add(left, old).Mod(left, curve).FillBytes(key)
		copy(chain, digest[32:])
		clear(digest)
	}

	return evmkit.PrivateKey(hexutil.Encode(key))
}
