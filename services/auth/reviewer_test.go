package auth_test

import (
	"context"
	"errors"
	"testing"

	"github.com/darcys22/steadmesh/services/auth"
)

func TestApprovalReviewerIdentity(t *testing.T) {
	var reviews int
	a := newAuth(t, map[string]token{
		"alice":   {user: "oidc:alice", audiences: []string{"steadmesh-approval"}},
		"seat":    {user: "system:serviceaccount:acme:lead", audiences: []string{"steadmesh-approval"}},
		"gateway": {user: "oidc:alice", audiences: []string{"steadmesh-gateway"}},
	}, &reviews)
	ctx := context.Background()
	if name, err := a.Reviewer(ctx, "alice"); err != nil || name != "oidc:alice" {
		t.Fatalf("human: %q, %v", name, err)
	}
	if _, err := a.Reviewer(ctx, "seat"); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("service account review: %v", err)
	}
	if _, err := a.Reviewer(ctx, "gateway"); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("wrong audience: %v", err)
	}
}
