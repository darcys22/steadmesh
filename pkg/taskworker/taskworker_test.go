package taskworker

import (
	"reflect"
	"testing"

	"github.com/darcys22/steadmesh/pkg/compile"
	"github.com/darcys22/steadmesh/pkg/runtimeapi"
	"github.com/darcys22/steadmesh/pkg/spec"
)

func TestWorkerManifestNeverWidensParent(t *testing.T) {
	p := compile.SeatManifest{IsRepresentative: true, PersonalMemory: "private", Workspace: spec.WorkspaceBinding{Persistent: true, Shared: []string{"repo"}}, Harness: spec.HarnessProfile{Model: &spec.ModelSelection{Connection: "model", ID: "pinned"}}, Capabilities: []compile.Capability{{Resource: "memory:a", Operations: []string{"read", "write", "search", "history"}}, {Resource: "connection:model", Operations: []string{"model.infer"}}, {Resource: "connection:other", Operations: []string{"model.infer"}}, {Resource: "workspace:shared", Operations: []string{"write"}}}}
	none := Manifest(p, nil)
	if len(none.Capabilities) != 1 || none.Capabilities[0].Resource != "connection:model" || none.IsRepresentative || none.Access != nil || none.Workspace.Persistent || len(none.Workspace.Shared) > 0 {
		t.Fatalf("default authority: %+v", none)
	}
	read := Manifest(p, []string{"memory.read"})
	if len(read.Capabilities) != 2 || len(read.Capabilities[0].Operations) != 3 || p.Capabilities[0].Operations[1] != "write" {
		t.Fatalf("intersection modified/widened parent: %+v", read)
	}
}

func TestManifestDoesNotInheritMarketplaceSkills(t *testing.T) {
	parent := compile.SeatManifest{Skills: &spec.SkillPolicy{Mode: spec.SkillModeAgentChoice, Marketplaces: []string{"approved"}}, SkillMarketplaces: map[string]spec.SkillMarketplace{"approved": {Repository: "owner/repo"}}}
	worker := Manifest(parent, []string{"skills.list", "skills.install"})
	if worker.Skills != nil || worker.SkillMarketplaces != nil {
		t.Fatal("worker inherited persistent skill authority")
	}
	if parent.Skills == nil || len(parent.SkillMarketplaces) != 1 {
		t.Fatal("parent manifest mutated")
	}
}

func TestWorkerManifestDoesNotInheritStartupFallback(t *testing.T) {
	parent := compile.SeatManifest{
		Harness:          spec.HarnessProfile{Model: &spec.ModelSelection{Connection: "primary", ID: "pinned"}, StartupFallback: &spec.StartupFallbackPolicy{Profiles: []string{"alternate"}, MaxAttempts: 2, TotalTimeout: "30s"}},
		StartupFallbacks: []compile.StartupFallbackCandidate{{Profile: "alternate", Harness: spec.HarnessProfile{Model: &spec.ModelSelection{Connection: "secondary", ID: "other"}}}},
		Capabilities:     []compile.Capability{{Resource: "connection:primary", Operations: []string{"model.infer"}}, {Resource: "connection:secondary", Operations: []string{"model.infer"}}},
	}
	worker := Manifest(parent, nil)
	if worker.Harness.StartupFallback != nil || len(worker.StartupFallbacks) != 0 || len(worker.Capabilities) != 1 || worker.Capabilities[0].Resource != "connection:primary" {
		t.Fatalf("worker inherited fallback authority: %+v", worker)
	}
	if parent.Harness.StartupFallback == nil || len(parent.StartupFallbacks) != 1 || len(parent.Capabilities) != 2 {
		t.Fatal("worker narrowing mutated parent")
	}
}

func TestScopedManifestIntersectsSeatTaskAndOperator(t *testing.T) {
	parent := compile.SeatManifest{
		WorkerPolicy: &spec.WorkerPolicy{ToolNames: []string{"memory.read", "memory.list"}, MemoryStores: []string{"alpha", "beta", "ungranted"}},
		Capabilities: []compile.Capability{
			{Resource: "memory:alpha", Operations: []string{"read", "search", "history", "write"}},
			{Resource: "memory:beta", Operations: []string{"read"}},
			{Resource: "memory:other", Operations: []string{"read"}},
			{Resource: "connection:github", Operations: []string{"repo.read", "issue.comment"}},
		},
	}
	req := runtimeapi.TaskRunRequest{Prompt: "review", ExecutionPolicy: &runtimeapi.TaskExecutionPolicy{ToolNames: []string{"memory.read", "memory.search"}, MemoryStores: []string{"alpha", "other", "ungranted"}}}
	if err := runtimeapi.ValidateTaskRun(&req); err != nil {
		t.Fatal(err)
	}
	got := EffectiveRequest(parent, req)
	if !reflect.DeepEqual(got.ExecutionPolicy, &runtimeapi.TaskExecutionPolicy{ToolNames: []string{"memory.read"}, MemoryStores: []string{"alpha", "ungranted"}}) {
		t.Fatalf("effective policy: %+v", got.ExecutionPolicy)
	}
	want := []compile.Capability{{Resource: "memory:alpha", Operations: []string{"read"}}}
	worker := ScopedManifest(parent, req)
	if worker.WorkerPolicy != nil || !reflect.DeepEqual(worker.Capabilities, want) {
		t.Fatalf("worker ceiling=%+v capabilities=%+v", worker.WorkerPolicy, worker.Capabilities)
	}
	// A caller omitting the task policy is still constrained by the operator.
	if caps := Manifest(parent, []string{"memory.search"}).Capabilities; len(caps) != 0 {
		t.Fatalf("omitted task policy widened authority: %+v", caps)
	}
	if caps := Manifest(parent, []string{"memory.read"}).Capabilities; len(caps) != 2 || caps[0].Resource != "memory:alpha" || caps[1].Resource != "memory:beta" {
		t.Fatalf("legacy request ignored store ceiling: %+v", caps)
	}
	// Replaying a permissive task after a template revokes all tools cannot
	// restore them from the immutable policy field.
	req.ToolNames = nil
	if caps := ScopedManifest(parent, req).Capabilities; len(caps) != 0 {
		t.Fatalf("revoked task tools restored: %+v", caps)
	}
}
