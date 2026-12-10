//go:build integration

package store

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/darcys22/steadmesh/pkg/spec"
	"github.com/darcys22/steadmesh/services/internal/orgfixture"
)

func TestFlowCompartmentsPersistThroughRemoval(t *testing.T) {
	db := open(t)
	ctx := context.Background()
	f := orgfixture.Spec()
	f.MemoryStores["confidential"] = spec.MemoryStore{}
	f.FlowCompartments = map[string]string{"memory:confidential": "payroll"}
	res := syncOrg(t, db, orgfixture.Compile(t, f))
	without := orgfixture.Spec()
	syncOrg(t, db, orgfixture.Compile(t, without))
	without.MemoryStores["confidential"] = spec.MemoryStore{}
	_, err := db.SyncOrganization(ctx, SyncInput{Key: "acme", Namespace: "acme", SourceUID: "uid-1", Manifest: orgfixture.Compile(t, without)})
	if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "memory:confidential") {
		t.Fatalf("relabeling retained memory as default: %v", err)
	}
	syncOrg(t, db, orgfixture.Compile(t, f))
	if err := db.DeleteOrganization(ctx, res.OrganizationID, false); err != nil {
		t.Fatal(err)
	}
	f.FlowCompartments = nil
	_, err = db.SyncOrganization(ctx, SyncInput{Key: "acme", Namespace: "acme", SourceUID: "uid-2", Manifest: orgfixture.Compile(t, f)})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("relabel after retain-on-delete: %v", err)
	}
}

func TestFlowCompartmentsRejectUnclassifiedExternalCaller(t *testing.T) {
	db := open(t)
	f := orgfixture.Spec()
	f.Seats = map[string]spec.Seat{"rep_a": f.Seats["rep_a"]}
	f.Grants = nil
	f.MessageRoutes = nil
	delete(f.ChannelBindings, "bob")
	f.FlowCompartments = map[string]string{
		"seat:rep_a": "payroll", "memory:rep_a": "payroll",
		"binding:alice": "payroll", "connection:slack": "payroll",
	}
	out := syncOrg(t, db, orgfixture.Compile(t, f))
	_, err := db.SendExternalMessage(context.Background(),
		ExternalPrincipal{OrganizationID: out.OrganizationID, RepresentativeSeatKey: "rep_a", CallerID: "desktop"},
		ExternalMessage{Body: "hello", IdempotencyKey: "request"})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("external caller should be denied, got %v", err)
	}
}

func TestFlowCompartmentsCredentialCannotBeRenamedAcrossBoundary(t *testing.T) {
	db := open(t)
	f := orgfixture.Spec()
	f.Connections["payroll_tracker"] = spec.Connection{Adapter: "linear", SecretRef: "k8s:payroll-api"}
	f.FlowCompartments = map[string]string{"connection:payroll_tracker": "payroll"}
	syncOrg(t, db, orgfixture.Compile(t, f))
	alias := f.Connections["payroll_tracker"]
	delete(f.Connections, "payroll_tracker")
	f.FlowCompartments = nil
	f.Connections["other"] = alias
	_, err := db.SyncOrganization(context.Background(), SyncInput{Key: "acme", Namespace: "acme", SourceUID: "uid-1", Manifest: orgfixture.Compile(t, f)})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("credential relabel: %v", err)
	}
}

func TestFlowCompartmentsRestrictRetirementSummaries(t *testing.T) {
	db := open(t)
	ctx := context.Background()
	f := orgfixture.Spec()
	publicRep := f.Seats["rep_b"]
	privateRep := f.Seats["rep_a"]
	worker := f.Seats["engineer"]
	worker.Teams = nil
	f.Seats = map[string]spec.Seat{"rep_a": privateRep, "rep_b": publicRep, "engineer": worker}
	f.Grants = nil
	f.MessageRoutes = nil
	b := f.ChannelBindings["alice"]
	c := f.Connections["slack"]
	c.SecretRef = "k8s:payroll-slack"
	c.AccountID = "TPAYROLL"
	f.Connections["payroll_slack"] = c
	b.Connection = "payroll_slack"
	f.ChannelBindings["alice"] = b
	f.FlowCompartments = map[string]string{
		"seat:rep_a": "payroll", "memory:rep_a": "payroll", "binding:alice": "payroll", "connection:payroll_slack": "payroll",
		"seat:engineer": "payroll", "memory:engineer": "payroll",
	}
	out := syncOrg(t, db, orgfixture.Compile(t, f))
	delete(f.Seats, "engineer")
	delete(f.FlowCompartments, "seat:engineer")
	syncOrg(t, db, orgfixture.Compile(t, f))
	retired, err := db.FinishRetirement(ctx, out.Seats["engineer"].SeatID, nil)
	if err != nil || retired == nil || len(retired.Notified) != 1 || retired.Notified[0] != "rep_a" {
		t.Fatalf("retirement recipients: %+v, %v", retired, err)
	}
}
