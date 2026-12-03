package completion

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestLoopbackCatalogFailureMakesOnlyOneRequest(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusTooManyRequests, http.StatusBadGateway} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				requests.Add(1)
				http.Error(w, "unavailable", status)
			}))
			defer server.Close()
			var result struct{}
			if err := getJSON(context.Background(), server.Client(), server.URL, &result); err == nil || requests.Load() != 1 {
				t.Fatalf("loopback failure: error=%v requests=%d", err, requests.Load())
			}
		})
	}
}

func TestLoopbackCatalogReadsLocalFixture(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"tag_name":"v1.9.0"}`)
	}))
	defer server.Close()
	var result struct {
		Tag string `json:"tag_name"`
	}
	if err := getJSON(context.Background(), server.Client(), server.URL, &result); err != nil || result.Tag != "v1.9.0" {
		t.Fatalf("loopback response: result=%+v error=%v", result, err)
	}
}
