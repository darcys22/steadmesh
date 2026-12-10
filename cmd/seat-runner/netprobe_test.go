package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDeniedProbeChecksTCPBeforeTLS(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	if blocked, err := deniedTCPBlocked(srv.URL, time.Second); err != nil || blocked {
		t.Fatalf("TLS server is reachable even with an untrusted certificate: blocked=%v err=%v", blocked, err)
	}
	if blocked, err := deniedTCPBlocked("://invalid", time.Second); err == nil || blocked {
		t.Fatalf("invalid endpoint is not evidence of enforcement: blocked=%v err=%v", blocked, err)
	}
}
