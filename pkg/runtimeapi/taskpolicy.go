package runtimeapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"

	"github.com/darcys22/steadmesh/pkg/spec"
)

// TaskExecutionPolicy is an explicit ceiling for a disposable worker. Empty
// lists grant no tools or stores. A nil policy preserves legacy task semantics.
type TaskExecutionPolicy struct {
	ToolNames    []string `json:"tool_names,omitempty"`
	MemoryStores []string `json:"memory_stores,omitempty"`
}

func (p TaskExecutionPolicy) Validate() error {
	return spec.WorkerPolicy(p).Validate()
}

func (p TaskExecutionPolicy) canonical() TaskExecutionPolicy {
	p.ToolNames = slices.Sorted(slices.Values(p.ToolNames))
	p.MemoryStores = slices.Sorted(slices.Values(p.MemoryStores))
	return p
}

// Digest identifies a versioned, order-independent task policy.
func (p TaskExecutionPolicy) Digest() string {
	b, _ := json.Marshal(p.canonical())
	h := sha256.Sum256(append([]byte("steadmesh.task-execution-policy.v1\x00"), b...))
	return hex.EncodeToString(h[:])
}

// DelegatedTools returns the intersection of the legacy tool selection and an
// explicit policy. With no legacy selection the policy itself selects tools.
// Admission persists the resulting selection before applying template checks.
func (r TaskRunRequest) DelegatedTools() []string {
	if r.ExecutionPolicy == nil {
		return slices.Clone(r.ToolNames)
	}
	names := slices.Clone(r.ExecutionPolicy.ToolNames)
	if r.ToolNames != nil {
		names = slices.DeleteFunc(names, func(n string) bool { return !slices.Contains(r.ToolNames, n) })
	}
	return names
}

// NarrowPolicy intersects an already admitted request with an operator ceiling.
// The admitted tool list may already reflect a template revocation.
func (r TaskRunRequest) NarrowPolicy(ceiling TaskExecutionPolicy) TaskRunRequest {
	effective := ceiling.canonical()
	effective.ToolNames = slices.DeleteFunc(effective.ToolNames, func(t string) bool {
		return !slices.Contains(r.ToolNames, t) || (r.ExecutionPolicy != nil && !slices.Contains(r.ExecutionPolicy.ToolNames, t))
	})
	if p := r.ExecutionPolicy; p != nil {
		effective.MemoryStores = slices.DeleteFunc(effective.MemoryStores, func(s string) bool { return !slices.Contains(p.MemoryStores, s) })
	}
	r.ToolNames = slices.Clone(effective.ToolNames)
	r.ExecutionPolicy = &effective
	return r
}
