//go:build integration

package platform_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/darcys22/steadmesh/pkg/runtimeapi"
	"github.com/darcys22/steadmesh/services/auth"
	"github.com/darcys22/steadmesh/services/internal/orgfixture"
	"github.com/darcys22/steadmesh/services/platform"
	"github.com/darcys22/steadmesh/services/store"
)

type approvalAuth struct{ auth.Authenticator }

func (approvalAuth) Reviewer(ctx context.Context, token string) (string, error) {
	if token == "review-token" {
		return "alice", nil
	}
	return "", auth.ErrUnauthenticated
}

func TestConnectorApprovalThroughHTTP(t *testing.T) {
	e := newEnvWith(t, false, func(o *platform.Options) { o.Auth = approvalAuth{o.Auth} })
	org := orgfixture.Spec()
	conn := org.Connections["tracker"]
	conn.ApprovalOperations = []string{"project.create"}
	conn.ApprovalReviewers = []string{"alice"}
	org.Connections["tracker"] = conn
	e.sync(org)
	lead := e.seat("lead")
	code, body := e.request("POST", runtimeapi.PathInternalSeats+e.seats["lead"]+"/probe", controllerToken, nil, struct{}{})
	if code != http.StatusOK && code != http.StatusAccepted {
		t.Fatalf("probe: %d %s", code, body)
	}
	execution := lead.next()
	if execution == nil {
		t.Fatal("missing execution")
	}
	h := map[string]string{runtimeapi.HeaderGeneration: fmt.Sprint(lead.gen), runtimeapi.HeaderExecution: execution.ExecutionID}
	invoke := func(args string) runtimeapi.ToolCallResult {
		t.Helper()
		code, body := e.request("POST", runtimeapi.PathToolCall+"connections.invoke", lead.token, h, runtimeapi.ToolCallRequest{Arguments: json.RawMessage(args)})
		var result runtimeapi.ToolCallResult
		if code != http.StatusOK || json.Unmarshal(body, &result) != nil {
			t.Fatalf("invoke: %d %s", code, body)
		}
		return result
	}
	const args = `{"connection":"tracker","operation":"project.create","params":{"name":"Apollo","team_id":"T1"}}`
	got := invoke(args)
	var pending struct {
		Code    string `json:"error"`
		Details struct {
			ID string `json:"approval_id"`
		} `json:"details"`
	}
	if !got.IsError || json.Unmarshal(got.Content, &pending) != nil || pending.Code != "approval_pending" || pending.Details.ID == "" || len(e.tracker.Calls()) != 0 {
		t.Fatalf("pending: %s", got.Content)
	}
	path := "/v1/connector-approvals/" + pending.Details.ID
	if code, _ := e.request("GET", path, lead.token, nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("seat on review endpoint: %d", code)
	}
	code, body = e.request("GET", path, "review-token", nil, nil)
	var review store.ConnectorApproval
	if code != http.StatusOK || json.Unmarshal(body, &review) != nil || review.ExecutionID != execution.ExecutionID || review.BindingHash == "" {
		t.Fatalf("review: %d %s", code, body)
	}
	code, body = e.request("POST", path+"/approved/"+review.BindingHash, "review-token", nil, nil)
	if code != http.StatusNoContent || len(e.tracker.Calls()) != 0 {
		t.Fatalf("decision: %d %s", code, body)
	}
	for range 2 {
		res := invoke(`{"operation":"project.create","connection":"tracker","params":{"team_id":"T1","name":"Apollo"}}`)
		if res.IsError || len(e.tracker.Calls()) != 1 {
			t.Fatalf("approved/replay: %s, calls=%d", res.Content, len(e.tracker.Calls()))
		}
	}
}
