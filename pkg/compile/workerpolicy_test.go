package compile_test

import (
	"testing"

	"github.com/darcys22/steadmesh/pkg/compile"
	"github.com/darcys22/steadmesh/pkg/spec"
)

func TestWorkerPolicyIsPinnedToParentRevision(t *testing.T) {
	s, _ := load(t, fixtures+"/valid/representative_and_worker.yaml")
	build := func(p *spec.WorkerPolicy) *compile.Manifest {
		t.Helper()
		seat := s.Seats["reviewer"]
		seat.WorkerPolicy = p
		s.Seats["reviewer"] = seat
		m, err := compile.Compile(s, compile.DefaultCatalog())
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	legacy := build(nil).Seats["reviewer"]
	empty := build(&spec.WorkerPolicy{}).Seats["reviewer"]
	scoped := build(&spec.WorkerPolicy{ToolNames: []string{"memory.search"}}).Seats["reviewer"]
	if empty.WorkerPolicy == nil || legacy.ConfigRevision == empty.ConfigRevision || empty.ConfigRevision == scoped.ConfigRevision {
		t.Fatal("changing the worker ceiling must invalidate workers on the previous parent revision")
	}
	for _, p := range []*spec.WorkerPolicy{
		{ToolNames: []string{"messages.send"}}, {MemoryStores: []string{"unknown_store"}},
	} {
		seat := s.Seats["reviewer"]
		seat.WorkerPolicy = p
		s.Seats["reviewer"] = seat
		if _, err := compile.Compile(s, compile.DefaultCatalog()); err == nil {
			t.Fatalf("accepted invalid worker policy %+v", p)
		}
	}
}
