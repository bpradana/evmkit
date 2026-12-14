package evmtest

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestForkCacheServesRecordedStateWithoutUpstream(t *testing.T) {
	upstream := new(FakeRPC)
	upstream.On("eth_getBalance").Return("0xa")

	server := &forkCache{
		directory: t.TempDir(),
		transport: upstream,
	}
	call := func(body string) string {
		t.Helper()

		result := httptest.NewRecorder()
		server.ServeHTTP(result, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)))

		if result.Code != http.StatusOK {
			t.Fatalf("cache HTTP %d: %s", result.Code, result.Body)
		}

		return result.Body.String()
	}

	request := `{"jsonrpc":"2.0","id":7,"method":"eth_getBalance","params":["0x0000000000000000000000000000000000000001","0x14"]}`
	if data := call(request); !strings.Contains(data, `"id":7,"jsonrpc":"2.0","result":"0xa"`) {
		t.Fatalf("capture = %s", data)
	}

	server.offline = true
	server.transport = nil

	updated := strings.Replace(request, `"id":7`, `"id":8`, 1)
	if data := call(updated); !strings.Contains(data, `"id":8,"jsonrpc":"2.0","result":"0xa"`) {
		t.Fatalf("cached = %s", data)
	}

	uncached := strings.Replace(updated, "0x14", "0x13", 1)
	if data := call(uncached); !strings.Contains(data, "offline fork cache miss") {
		t.Fatalf("cache miss = %s", data)
	}
}
