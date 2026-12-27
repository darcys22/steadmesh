package api

import (
	"net/http"
	"net/http/httputil"
	"net/url"
	"time"

	"github.com/darcys22/steadmesh/services/components"
)

func componentProxy(u *url.URL, role components.Role) http.Handler {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.ResponseHeaderTimeout = 65 * time.Second
	return &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(u)
			// Forward caller authentication to the component for a fresh policy
			// check; never attach an elevated service identity.
			p.Out.Header.Del("Idempotency-Key")
			p.Out.Header.Del("X-Idempotency-Key")
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			writeError(w, http.StatusServiceUnavailable, "unavailable", string(role)+" component unavailable; check the operation before retrying a write")
		},
		FlushInterval: -1,
	}
}

func (s *server) routeComponent(w http.ResponseWriter, req *http.Request, role components.Role) bool {
	if proxy, ok := s.proxies[role]; ok {
		proxy.ServeHTTP(w, req)
		return true
	}
	return false
}
