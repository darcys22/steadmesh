//go:build integration

package platform_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/darcys22/steadmesh/pkg/runtimeapi"
	"github.com/darcys22/steadmesh/pkg/spec"
	"github.com/darcys22/steadmesh/pkg/taskworker"
	"github.com/darcys22/steadmesh/services/auth"
	"github.com/darcys22/steadmesh/services/internal/orgfixture"
	"github.com/google/uuid"
)

func TestOperatorWorkerPolicyThroughHTTP(t *testing.T) {
	e := newEnv(t)
	org := orgfixture.Spec()
	engineer := org.Seats["engineer"]
	engineer.WorkerPolicy = &spec.WorkerPolicy{ToolNames: []string{"memory.stores"}, MemoryStores: []string{"engineering"}}
	org.Seats["engineer"] = engineer
	e.sync(org)
	parent := e.seat("engineer")
	code, body := e.request("POST", runtimeapi.PathInternalSeats+e.seats["engineer"]+"/probe", controllerToken, nil, struct{}{})
	if code != http.StatusOK && code != http.StatusAccepted {
		t.Fatalf("probe: %d %s", code, body)
	}
	delivery := parent.next()
	if delivery == nil {
		t.Fatal("expected a parent execution")
	}
	headers := map[string]string{runtimeapi.HeaderGeneration: fmt.Sprint(parent.gen), runtimeapi.HeaderExecution: delivery.ExecutionID}
	// A legacy caller supplies only tool_names. The operator ceiling still applies.
	req := runtimeapi.TaskRunRequest{RequestID: uuid.NewString(), Prompt: "inventory", ToolNames: []string{"memory.stores", "memory.read"}}
	code, body = e.request("POST", runtimeapi.PathTaskRuns, parent.token, headers, req)
	if code != http.StatusCreated {
		t.Fatalf("start: %d %s", code, body)
	}
	var run runtimeapi.TaskRun
	if err := json.Unmarshal(body, &run); err != nil {
		t.Fatal(err)
	}
	want := runtimeapi.TaskExecutionPolicy(*engineer.WorkerPolicy)
	if run.ExecutionPolicySHA256 != want.Digest() {
		t.Fatalf("stored worker policy digest = %q, want %q", run.ExecutionPolicySHA256, want.Digest())
	}
	const worker = "scoped-worker"
	e.auth.AddSeat(worker, auth.Seat{SeatID: e.seats["engineer"], TaskRunID: run.ID, PodUID: "scoped-pod"})
	code, body = e.request("POST", runtimeapi.PathTaskWorker+"/claim", worker, nil, struct{}{})
	if code != http.StatusOK {
		t.Fatalf("claim: %d %s", code, body)
	}
	var boot taskworker.Bootstrap
	if err := json.Unmarshal(body, &boot); err != nil || boot.Run.ExecutionPolicySHA256 != want.Digest() {
		t.Fatalf("claimed worker policy: %s (%v)", body, err)
	}
	call := runtimeapi.ToolCallRequest{Arguments: json.RawMessage(`{}`)}
	code, body = e.request("POST", runtimeapi.PathToolCall+"memory.stores", worker, nil, call)
	var result runtimeapi.ToolCallResult
	if code != http.StatusOK || json.Unmarshal(body, &result) != nil || result.IsError {
		t.Fatalf("memory.stores: %d %s", code, body)
	}
	var inventory struct {
		Stores []runtimeapi.MemoryStoreInfo `json:"stores"`
	}
	if err := json.Unmarshal(result.Content, &inventory); err != nil || len(inventory.Stores) != 1 || inventory.Stores[0].Key != "engineering" {
		t.Fatalf("store scope: %s (%v)", result.Content, err)
	}
	code, body = e.request("POST", runtimeapi.PathToolCall+"memory.read", worker, nil, call)
	if code != http.StatusForbidden {
		t.Fatalf("excluded tool: %d %s", code, body)
	}

	engineer.WorkerPolicy = &spec.WorkerPolicy{}
	org.Seats["engineer"] = engineer
	e.sync(org)
	code, body = e.request("POST", runtimeapi.PathToolCall+"memory.stores", worker, nil, call)
	if code != http.StatusForbidden {
		t.Fatalf("worker from revoked revision: %d %s", code, body)
	}
}
