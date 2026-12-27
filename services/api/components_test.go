package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/darcys22/steadmesh/services/components"
)

func TestComponentProxyForwardsCallerAndNeverFallsBack(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/tools/board.post" || r.Header.Get("Authorization") != "Bearer seat-token" ||
			r.Header.Get("X-Steadmesh-Generation") != "7" || r.Header.Get("X-Steadmesh-Execution") != "exec" {
			t.Errorf("missing request identity: %v %v", r.URL, r.Header)
		}
		w.WriteHeader(http.StatusCreated)
	}))
	u, _ := url.Parse(upstream.URL)
	proxy := componentProxy(u, components.Board)
	request := func() *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/v1/tools/board.post", strings.NewReader(`{"arguments":{}}`))
		r.Header.Set("Authorization", "Bearer seat-token")
		r.Header.Set("X-Steadmesh-Generation", "7")
		r.Header.Set("X-Steadmesh-Execution", "exec")
		return r
	}
	w := httptest.NewRecorder()
	proxy.ServeHTTP(w, request())
	if w.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	upstream.Close()
	w = httptest.NewRecorder()
	proxy.ServeHTTP(w, request())
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "board component unavailable") {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
}
