//go:build integration

package store

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/darcys22/steadmesh/services/internal/orgfixture"
	"github.com/google/uuid"
)

func TestConnectorApprovalAdmission(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	sp := orgfixture.Spec()
	policy := sp.Connections["tracker"]
	policy.ApprovalOperations = []string{"project.create"}
	policy.ApprovalReviewers = []string{"alice"}
	sp.Connections["tracker"] = policy
	org := syncOrg(t, s, orgfixture.Compile(t, sp))
	seat := org.Seats["lead"]
	f := lease(t, s, seat.SeatID)
	in := NewOperation{OrganizationID: org.OrganizationID, SeatID: seat.SeatID, ExecutionID: uuid.NewString(),
		PolicyRevision: seat.PolicyRevision, Connection: "tracker", Operation: "project.create", Target: "team-a",
		Arguments: json.RawMessage(`{"name":"new project"}`), RequestHash: "canonical-request", IdempotencyKey: "key-1"}
	if _, _, err := s.BeginOperation(ctx, f, in); !errors.Is(err, ErrFenced) {
		t.Fatalf("unbound execution: %v", err)
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO executions(id,seat_id,lease_generation,config_revision,harness_adapter) VALUES($1,$2,$3,'cfg','fake')`, in.ExecutionID, f.SeatID, f.Generation); err != nil {
		t.Fatal(err)
	}
	request := func(action NewOperation, state string) ConnectorApproval {
		t.Helper()
		op, created, err := s.BeginOperation(ctx, f, action)
		var a *ApprovalNeeded
		if op != nil || created || !errors.As(err, &a) || a.State != state {
			t.Fatalf("expected %s approval; op=%v, created=%t, err=%v", state, op, created, err)
		}
		got, err := s.ConnectorApprovals(ctx, "alice", a.ID)
		if err != nil || len(got) != 1 {
			t.Fatalf("approval detail: %+v %v", got, err)
		}
		return got[0]
	}
	a := request(in, "pending")
	list, err := s.ConnectorApprovals(ctx, "alice", "")
	if err != nil || len(list) != 1 || len(list[0].Arguments) != 0 || a.Target != "team-a" || len(a.Arguments) == 0 {
		t.Fatalf("list/detail: %+v %+v %v", list, a, err)
	}
	if _, err := s.ConnectorApprovals(ctx, "mallory", a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unlisted reviewer saw request: %v", err)
	}
	for _, d := range []struct{ reviewer, hash string }{{"mallory", a.BindingHash}, {"alice", "different-hash"}} {
		if err := s.DecideConnectorApproval(ctx, d.reviewer, a.ID, d.hash, "approved"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("invalid review: %v", err)
		}
	}
	if err := s.DecideConnectorApproval(ctx, "alice", a.ID, a.BindingHash, "approved"); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*NewOperation){
		func(x *NewOperation) {
			x.Arguments = json.RawMessage(`{"name":"other"}`)
			x.RequestHash = "other-request"
		},
		func(x *NewOperation) { x.Target = "team-b" },
		func(x *NewOperation) { x.IdempotencyKey = "other-key" },
	} {
		changed := in
		mutate(&changed)
		if request(changed, "pending").ID == a.ID {
			t.Fatal("changed action reused approval")
		}
	}
	var wg sync.WaitGroup
	var results [2]struct {
		id      string
		created bool
		err     error
	}
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			op, created, err := s.BeginOperation(ctx, f, in)
			results[i].created, results[i].err = created, err
			if op != nil {
				results[i].id = op.ID
			}
		}()
	}
	wg.Wait()
	if results[0].err != nil || results[1].err != nil || results[0].id == "" || results[0].id != results[1].id || results[0].created == results[1].created {
		t.Fatalf("concurrent admission: %+v", results)
	}
	again, err := s.ConnectorApprovals(ctx, "alice", a.ID)
	if err != nil || len(again) != 1 || again[0].State != "consumed" {
		t.Fatalf("consumption: %+v %v", again, err)
	}

	retry := in
	retry.ExecutionID = uuid.NewString()
	if got, created, err := s.BeginOperation(ctx, f, retry); err != nil || created || got.ID != results[0].id {
		t.Fatalf("receipt replay: op=%v, created=%t, err=%v", got, created, err)
	}

	in.IdempotencyKey = "denied"
	d := request(in, "pending")
	if err := s.DecideConnectorApproval(ctx, "alice", d.ID, d.BindingHash, "denied"); err != nil {
		t.Fatal(err)
	}
	request(in, "denied")
	if _, err := s.pool.Exec(ctx, `UPDATE connector_approvals SET expires_at=now()-interval '1 minute' WHERE id=$1`, d.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.PruneConnectorApprovalArguments(ctx); err != nil {
		t.Fatal(err)
	}
	history, err := s.ConnectorApprovals(ctx, "alice", d.ID)
	if err != nil || len(history) != 1 || len(history[0].Arguments) != 0 || history[0].DecidedBy != "alice" {
		t.Fatalf("historical review: %+v %v", history, err)
	}
	replacement := request(in, "pending")
	if replacement.ID == d.ID {
		t.Fatal("expired review id was recycled")
	}
	if err := s.DecideConnectorApproval(ctx, "alice", d.ID, d.BindingHash, "approved"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("stale decision: %v", err)
	}
	if err := s.DecideConnectorApproval(ctx, "alice", replacement.ID, replacement.BindingHash, "approved"); err != nil {
		t.Fatal(err)
	}
	sp.DisplayName = "Changed"
	syncOrg(t, s, orgfixture.Compile(t, sp))
	sp.DisplayName = "Acme"
	syncOrg(t, s, orgfixture.Compile(t, sp))
	if request(in, "pending").BindingHash == replacement.BindingHash {
		t.Fatal("restored policy revived old approval")
	}
	if _, err := s.pool.Exec(ctx, `UPDATE executions SET state='completed' WHERE id=$1`, in.ExecutionID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.BeginOperation(ctx, f, in); !errors.Is(err, ErrFenced) {
		t.Fatalf("completed execution: %v", err)
	}
}
