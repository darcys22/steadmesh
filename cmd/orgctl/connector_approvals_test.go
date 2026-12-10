package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestConnectorApprovalCLI(t *testing.T) {
	const id = "075a62af-2b4a-48e8-bdf7-480a66808398"
	hash := strings.Repeat("a", 64)
	var method, path, auth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path, auth = r.Method, r.URL.Path, r.Header.Get("Authorization")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	t.Setenv("STEADMESH_APPROVAL_URL", server.URL)
	t.Setenv("STEADMESH_APPROVAL_TOKEN", "human-token")
	for _, tc := range []struct {
		args                 []string
		wantMethod, wantPath string
	}{
		{[]string{"list"}, "GET", ""},
		{[]string{"show", id}, "GET", "/" + id},
		{[]string{"approve", id, hash}, "POST", "/" + id + "/approved/" + hash},
		{[]string{"deny", id, hash}, "POST", "/" + id + "/denied/" + hash},
	} {
		if err := run(append([]string{"approvals"}, tc.args...)); err != nil {
			t.Fatal(err)
		}
		if auth != "Bearer human-token" || method != tc.wantMethod || path != "/v1/connector-approvals"+tc.wantPath {
			t.Fatalf("request for %v: %s %s", tc.args, method, path)
		}
	}
	if err := runApprovals([]string{"approve", id}); err == nil {
		t.Fatal("missing hash accepted")
	}
	if err := runApprovals([]string{"--endpoint", "http://example.test", "list"}); err == nil {
		t.Fatal("insecure remote URL accepted")
	}
}
