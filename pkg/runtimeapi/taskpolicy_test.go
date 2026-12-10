package runtimeapi

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestTaskPolicyAdmissionAndStableDigest(t *testing.T) {
	initial := TaskExecutionPolicy{ToolNames: []string{"memory.search", "memory.read"}, MemoryStores: []string{"b", "a"}}
	req := TaskRunRequest{Prompt: "read", ExecutionPolicy: &initial}
	if err := ValidateTaskRun(&req); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(req.ToolNames, []string{"memory.read", "memory.search"}) || req.ExecutionPolicy.Digest() != initial.Digest() || initial.ToolNames[0] != "memory.search" {
		t.Fatal("policy failed to canonicalize without mutating caller")
	}
	req.ToolNames = []string{}
	if err := ValidateTaskRun(&req); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	var persisted TaskRunRequest
	if err := json.Unmarshal(b, &persisted); err != nil {
		t.Fatal(err)
	}
	if err := ValidateTaskRun(&persisted); err != nil {
		t.Fatal(err)
	}
	if len(persisted.ToolNames) != 0 || len(persisted.ExecutionPolicy.ToolNames) != 0 {
		t.Fatalf("empty selection grew on retry: %+v", persisted)
	}
}

func TestTaskPolicyValidationDenyUnknownToolsAndWildcards(t *testing.T) {
	for _, p := range []TaskExecutionPolicy{
		{ToolNames: []string{"connections.invoke"}}, {ToolNames: []string{"tasks.start"}},
		{MemoryStores: []string{"*"}}, {MemoryStores: []string{"team", "team"}},
	} {
		req := TaskRunRequest{Prompt: "read", ExecutionPolicy: &p}
		if err := ValidateTaskRun(&req); err == nil {
			t.Fatalf("invalid policy admitted: %+v", p)
		}
	}
}

func TestElasticTeamEmptySelectionDoesNotAliasPolicyOnlyRequest(t *testing.T) {
	policy := &TaskExecutionPolicy{ToolNames: []string{"memory.read"}, MemoryStores: []string{"team"}}
	body := func(tools []string) string {
		req := ElasticTeamRequest{Workers: []ElasticWorkerRequest{{Name: "review", Template: "reader", Task: TaskRunRequest{Prompt: "review", ToolNames: tools, ExecutionPolicy: policy}}}}
		if err := ValidateElasticTeam(&req); err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	if body(nil) == body([]string{}) {
		t.Fatal("empty selection and policy-only selection would share an idempotency digest")
	}
}
