package contract_test

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/contract"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/ethereum/go-ethereum/common"
)

type explorerTransport func(*http.Request) (*http.Response, error)

func (roundTrip explorerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return roundTrip(r)
}

func TestFromAddressBindsImplementationABIToProxy(t *testing.T) {
	fake := new(evmtest.FakeRPC)
	proxy := common.HexToAddress("0x1234")
	implementation := common.HexToAddress("0x5678")

	fake.On("eth_chainId").Return("0x1")
	fake.On("eth_blockNumber").Return("0x21")
	fake.On("eth_getCode").Return("0x363d3d373d3d3d363d73" + implementation.Hex()[2:] + "5af43d82803e903d91602b57fd5bf3")
	fake.On("eth_getCode").Return("0x6000")
	fake.On("eth_getStorageAt").Return(common.Hash{}.Hex())

	client, err := evmkit.Dial(t.Context(), "https://rpc.example", evmkit.WithTransport(fake))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = client.Close()
	})

	lookup := explorerTransport(func(request *http.Request) (*http.Response, error) {
		if request.URL.Host != "sourcify.dev" || !strings.HasSuffix(request.URL.Path, "/1/"+implementation.Hex()) {
			t.Fatalf("unexpected explorer request %s", request.URL)
		}

		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"abi":[{"type":"function","name":"totalSupply","stateMutability":"view","inputs":[],"outputs":[{"type":"uint256"}]}]}`)),
		}, nil
	})

	c, err := contract.FromAddress(t.Context(), client, proxy, contract.VerifiedABIOptions{
		HTTPClient: &http.Client{
			Transport: lookup,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	if c.Address() != proxy {
		t.Fatalf("bound address = %s, want proxy %s", c.Address(), proxy)
	}

	if _, err := c.Pack("totalSupply"); err != nil {
		t.Fatal(err)
	}
}
