package spec

import (
	"fmt"
	"regexp"
)

// WorkerPolicy caps the tools and memory stores available to a disposable worker.
// A present policy with missing or empty lists grants no access in that dimension.
type WorkerPolicy struct {
	// +optional
	// +kubebuilder:validation:MaxItems=7
	ToolNames []string `json:"tool_names,omitempty"`
	// +optional
	// +kubebuilder:validation:MaxItems=64
	MemoryStores []string `json:"memory_stores,omitempty"`
}

var workerStoreKey = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

func DelegableWorkerTool(name string) bool {
	switch name {
	case "memory.stores", "memory.read", "memory.list", "memory.history", "memory.search", "work.get", "work.list":
		return true
	}
	return false
}

func (p WorkerPolicy) Validate() error {
	if len(p.ToolNames) > 7 || len(p.MemoryStores) > 64 {
		return fmt.Errorf("worker policy exceeds 7 tools or 64 memory stores")
	}
	tools := make(map[string]bool, len(p.ToolNames))
	for _, name := range p.ToolNames {
		if !DelegableWorkerTool(name) || tools[name] {
			return fmt.Errorf("invalid or duplicate worker tool %q", name)
		}
		tools[name] = true
	}
	stores := make(map[string]bool, len(p.MemoryStores))
	for _, name := range p.MemoryStores {
		if !workerStoreKey.MatchString(name) || stores[name] {
			return fmt.Errorf("invalid or duplicate memory store %q", name)
		}
		stores[name] = true
	}
	return nil
}
