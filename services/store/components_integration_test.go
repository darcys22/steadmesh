//go:build integration

package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/darcys22/steadmesh/pkg/runtimeapi"
	"github.com/darcys22/steadmesh/pkg/spec"
	"github.com/darcys22/steadmesh/services/internal/orgfixture"
)

func TestComponentScopedOutboxClaims(t *testing.T) {
	ctx := context.Background()
	st := open(t)
	s := orgfixture.Spec()
	s.Connections["term"] = spec.Connection{Adapter: "terminal", SecretRef: "k8s:term"}
	s.ChannelBindings["bob"] = spec.ChannelBinding{Connection: "term", ExternalUserID: orgfixture.UserB, Seat: "rep_b"}
	m := orgfixture.Compile(t, s)
	res := syncOrg(t, st, m)
	org := res.OrganizationID
	alice, bob := res.Seats["rep_a"].SeatID, res.Seats["rep_b"].SeatID
	send := func(seat, binding, conn, body string) *Sent {
		t.Helper()
		v, err := st.ReplyToHuman(ctx, lease(t, st, seat), HumanReply{OrganizationID: org, SeatID: seat,
			Binding: binding, Connection: conn, Body: body})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	a := send(alice, "alice", "slack", "slack reply")
	b := send(bob, "bob", "term", "terminal reply")
	if items, err := st.ClaimOutboxForAdapters(ctx, 10, []string{}); err != nil || len(items) != 0 {
		t.Fatalf("empty adapter list claimed: %+v, %v", items, err)
	}
	items, err := st.ClaimOutboxForAdapters(ctx, 10, []string{"terminal"})
	if err != nil || len(items) != 1 || items[0].MessageID != b.MessageID || items[0].Adapter != "terminal" ||
		!items[0].TargetPinned || items[0].RecipientExternalUser != orgfixture.UserB || items[0].RecipientSeat != "rep_b" {
		t.Fatalf("terminal claim: %+v %v", items, err)
	}
	if again, err := st.ClaimOutboxForAdapters(ctx, 10, []string{"terminal"}); err != nil || len(again) != 0 {
		t.Fatalf("duplicate terminal claim: %+v %v", again, err)
	}
	slack, err := st.ClaimOutboxForAdapters(ctx, 10, []string{"slack"})
	if err != nil || len(slack) != 1 || slack[0].MessageID != a.MessageID || slack[0].Adapter != "slack" ||
		!slack[0].TargetPinned || slack[0].RecipientAccount != orgfixture.Account || slack[0].RecipientExternalUser != orgfixture.UserA {
		t.Fatalf("Slack claim: %+v %v", slack, err)
	}
}

func TestComponentVerificationRevisionAndFreshness(t *testing.T) {
	ctx := context.Background()
	st := open(t)
	m := orgfixture.Manifest(t)
	res := syncOrg(t, st, m)
	report := runtimeapi.VerifyResponse{Connections: map[string]runtimeapi.CheckResult{"slack": {OK: true}}}
	if err := st.RecordComponentVerification(ctx, res.OrganizationID, "slack", m.Digest, report); err != nil {
		t.Fatal(err)
	}
	if got, err := st.ComponentVerification(ctx, res.OrganizationID, "slack", m.Digest, time.Minute); err != nil || !got.Connections["slack"].OK {
		t.Fatalf("read report: %+v %v", got, err)
	}
	if _, err := st.ComponentVerification(ctx, res.OrganizationID, "slack", "new-revision", time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("wrong revision: %v", err)
	}
	if _, err := st.pool.Exec(ctx, `UPDATE component_verifications SET checked_at = now() - interval '3 minutes'`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ComponentVerification(ctx, res.OrganizationID, "slack", m.Digest, time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("stale report: %v", err)
	}
}

func TestComponentIngressFencedOnManifest(t *testing.T) {
	ctx := context.Background()
	st := open(t)
	m := orgfixture.Manifest(t)
	res := syncOrg(t, st, m)
	_, err := st.IngestHuman(ctx, HumanMessage{OrganizationID: res.OrganizationID, ManifestDigest: "stale",
		Connection: "slack", Binding: "alice", RepresentativeID: res.Seats["rep_a"].SeatID, ExternalUserID: orgfixture.UserA,
		EventID: "old", Body: "must not be accepted"})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("stale ingress: %v", err)
	}
}

func TestComponentOutboxKeepsOriginalRecipientWhenBindingChanges(t *testing.T) {
	ctx := context.Background()
	st := open(t)
	s := orgfixture.Spec()
	m := orgfixture.Compile(t, s)
	res := syncOrg(t, st, m)
	org := res.OrganizationID
	alice := res.Seats["rep_a"].SeatID
	f := lease(t, st, alice)
	_, err := st.ReplyToHuman(ctx, f, HumanReply{OrganizationID: org, SeatID: alice, ManifestDigest: m.Digest,
		Binding: "alice", Connection: "slack", Body: "before reassignment"})
	if err != nil {
		t.Fatal(err)
	}
	changed := s.ChannelBindings["alice"]
	changed.ExternalUserID = "U0CHARLIE"
	s.ChannelBindings["alice"] = changed
	newManifest := orgfixture.Compile(t, s)
	syncOrg(t, st, newManifest)
	_, err = st.ReplyToHuman(ctx, f, HumanReply{OrganizationID: org, SeatID: alice, ManifestDigest: m.Digest,
		Binding: "alice", Connection: "slack", Body: "stale manifest"})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("stale manifest accepted: %v", err)
	}
	items, err := st.ClaimOutboxForAdapters(ctx, 10, []string{"slack"})
	if err != nil || len(items) != 1 || items[0].RecipientExternalUser != orgfixture.UserA {
		t.Fatalf("queued recipient was changed: %+v, %v", items, err)
	}
}
