// Package taskworker defines the narrowed bootstrap for disposable task runs.
package taskworker

import (
	"slices"
	"strings"

	"github.com/darcys22/steadmesh/pkg/compile"
	"github.com/darcys22/steadmesh/pkg/runtimeapi"
)

type Bootstrap struct {
	Instructions string               `json:"instructions,omitempty"`
	Run          runtimeapi.TaskRun   `json:"run"`
	Manifest     compile.SeatManifest `json:"manifest"`
	Identity     runtimeapi.Bootstrap `json:"identity"`
}

// EffectiveRequest uses the operator ceiling from the pinned seat revision.
func EffectiveRequest(parent compile.SeatManifest, req runtimeapi.TaskRunRequest) runtimeapi.TaskRunRequest {
	if parent.WorkerPolicy != nil {
		return req.NarrowPolicy(runtimeapi.TaskExecutionPolicy(*parent.WorkerPolicy))
	}
	if req.ExecutionPolicy != nil {
		return req.NarrowPolicy(*req.ExecutionPolicy)
	}
	return req
}

func memoryOpAllowed(op string, req runtimeapi.TaskRunRequest) bool {
	if req.ExecutionPolicy == nil {
		return slices.Contains([]string{"read", "list", "search", "history"}, op)
	}
	switch op {
	case "read":
		for _, t := range []string{"memory.stores", "memory.read", "memory.list", "work.get", "work.list"} {
			if slices.Contains(req.ToolNames, t) {
				return true
			}
		}
	case "search", "history":
		return slices.Contains(req.ToolNames, "memory."+op)
	}
	return false
}

// Manifest intersects current parent grants with the worker's fixed read-only
// surface. It never adds a grant, route, access profile or workspace binding.
func Manifest(parent compile.SeatManifest, toolNames []string) compile.SeatManifest {
	return ScopedManifest(parent, runtimeapi.TaskRunRequest{ToolNames: toolNames})
}

// ScopedManifest also applies the immutable task's store and operation limits.
func ScopedManifest(parent compile.SeatManifest, req runtimeapi.TaskRunRequest) compile.SeatManifest {
	req = EffectiveRequest(parent, req)
	toolNames := req.ToolNames
	out := parent
	// Task workers keep the primary model only, never the parent's startup chain.
	out.StartupFallbacks = nil
	out.Harness.StartupFallback = nil
	out.Capabilities = nil
	out.WorkerPolicy = nil
	out.Access = nil
	// Disposable workers do not inherit persistent skill-management authority.
	out.Skills = nil
	out.SkillMarketplaces = nil
	out.SendTo = nil
	out.ReceiveFrom = nil
	out.ChannelBindings = nil
	out.IsRepresentative = false
	out.PersonalMemory = ""
	out.AdoptFrom = ""
	out.Workspace.Persistent = false
	out.Workspace.Shared = nil
	for _, c := range parent.Capabilities {
		allowed := []string{}
		if key, ok := strings.CutPrefix(c.Resource, "memory:"); ok && len(toolNames) > 0 {
			if p := req.ExecutionPolicy; p != nil && !slices.Contains(p.MemoryStores, key) {
				continue
			}
			for _, op := range c.Operations {
				if memoryOpAllowed(op, req) {
					allowed = append(allowed, op)
				}
			}
		}
		if parent.Harness.Model != nil && c.Resource == "connection:"+parent.Harness.Model.Connection && slices.Contains(c.Operations, "model.infer") {
			allowed = []string{"model.infer"}
		}
		if len(allowed) > 0 {
			c.Operations = allowed
			out.Capabilities = append(out.Capabilities, c)
		}
	}
	return out
}
