package compile_test

import (
	"strings"
	"testing"

	"github.com/darcys22/steadmesh/pkg/compile"
)

func TestConnectorApprovalPolicies(t *testing.T) {
	for _, tc := range []struct {
		name, op, reviewer, delivery, want string
	}{
		{"protected platform write", "issue.comment", "oidc:alice", "platform", ""},
		{"unmediated credential", "issue.comment", "oidc:alice", "sandbox", "require platform credential delivery"},
		{"machine identity", "issue.comment", "system:serviceaccount:demo:writer", "platform", "non-system"},
		{"missing reviewers", "issue.comment", "", "platform", "both approval_operations and approval_reviewers"},
		{"unhandled operation", "issue.close", "oidc:alice", "platform", "supported gateway write"},
		{"read", "issue.read", "oidc:alice", "platform", "supported gateway write"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := withAccess(t)
			s.AccessProfiles["github"].GitHub.Delivery = tc.delivery
			conn := s.Connections["github"]
			conn.ApprovalOperations = []string{tc.op}
			if tc.reviewer != "" {
				conn.ApprovalReviewers = []string{tc.reviewer}
			}
			s.Connections["github"] = conn
			_, err := compile.Compile(s, compile.DefaultCatalog())
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("compile: %v, want %q", err, tc.want)
			}
		})
	}
}
