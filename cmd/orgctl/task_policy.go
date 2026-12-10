package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/darcys22/steadmesh/api/v1alpha1"
	"github.com/darcys22/steadmesh/pkg/compile"
	"github.com/darcys22/steadmesh/pkg/runtimeapi"
	"github.com/darcys22/steadmesh/runtime/kube"
	seatpolicy "github.com/darcys22/steadmesh/services/policy"
)

// Each phrase selects one operation. All selected operations apply to every
// named store. A request for different permissions on different stores must be
// expressed as separate tasks, since a TaskExecutionPolicy is a cross product.
var policyVerbs = map[string]struct{ tool, grant string }{
	"list stores":     {"memory.stores", "read"},
	"list records":    {"memory.list", "read"},
	"read records":    {"memory.read", "read"},
	"search records":  {"memory.search", "search"},
	"read history":    {"memory.history", "history"},
	"read work items": {"work.get", "read"},
	"list work items": {"work.list", "read"},
}

// Use the same namespace-scoped, revision-checked ConfigMap the controller
// publishes to the runtime. Missing or stale manifests cannot provide a ceiling.
func readTaskPolicySeat(ctx context.Context, c client.Reader, seat *v1alpha1.AgentSeat) (compile.SeatManifest, error) {
	var cm corev1.ConfigMap
	var sm compile.SeatManifest
	if err := c.Get(ctx, types.NamespacedName{Namespace: seat.Namespace, Name: seat.Spec.ManifestConfigMap}, &cm); err != nil {
		return sm, fmt.Errorf("read seat manifest: %w", err)
	}
	if !metav1.IsControlledBy(&cm, seat) {
		return sm, errors.New("manifest is not owned by the selected seat")
	}
	if err := json.Unmarshal([]byte(cm.Data[kube.ManifestFile]), &sm); err != nil {
		return sm, fmt.Errorf("decode seat manifest: %w", err)
	}
	if sm.Key != seat.Spec.SeatKey || sm.ConfigRevision == "" || sm.ConfigRevision != seat.Spec.ConfigRevision || cm.Annotations[kube.AnnotationConfigRevision] != sm.ConfigRevision {
		return sm, errors.New("manifest identity or revision differs from the selected seat")
	}
	return sm, nil
}

type taskPolicyProposal struct {
	SeatID         string                         `json:"seat_id"`
	OrganizationID string                         `json:"organization_id"`
	ConfigRevision string                         `json:"config_revision"`
	Intent         string                         `json:"intent"`
	Policy         runtimeapi.TaskExecutionPolicy `json:"execution_policy"`
	PolicyDigest   string                         `json:"policy_sha256"`
}

func proposeTaskPolicy(seat *v1alpha1.AgentSeat, sm compile.SeatManifest, intent string) (taskPolicyProposal, error) {
	var proposal taskPolicyProposal
	intent = strings.TrimSpace(intent)
	if len(intent) > 4096 {
		return proposal, errors.New("policy intent exceeds 4096 bytes")
	}
	if seat.Spec.ConfigRevision == "" || seat.Spec.SeatID == "" || seat.Spec.OrganizationID == "" || seat.Spec.Retired {
		return proposal, errors.New("policy proposal requires an active seat with a committed revision")
	}
	sentence := strings.TrimSpace(strings.TrimSuffix(intent, "."))
	policy := runtimeapi.TaskExecutionPolicy{ToolNames: []string{}, MemoryStores: []string{}}
	if !strings.EqualFold(sentence, "use no tools") {
		actions, stores, found := strings.Cut(sentence, " in ")
		if !found {
			return proposal, errors.New("use a complete policy such as 'Read records and search records in engineering, runbooks' or 'Use no tools'")
		}
		for name := range strings.SplitSeq(stores, ",") {
			name = strings.TrimSpace(name)
			if sm.WorkerPolicy != nil && !slices.Contains(sm.WorkerPolicy.MemoryStores, name) {
				return proposal, fmt.Errorf("memory %q exceeds the seat worker policy", name)
			}
			if name == "" || slices.Contains(policy.MemoryStores, name) {
				return proposal, fmt.Errorf("invalid or duplicate memory store %q", name)
			}
			policy.MemoryStores = append(policy.MemoryStores, name)
		}
		for action := range strings.SplitSeq(strings.ToLower(actions), " and ") {
			verb, ok := policyVerbs[action]
			if !ok || slices.Contains(policy.ToolNames, verb.tool) {
				return proposal, fmt.Errorf("unsupported or duplicate action %q", action)
			}
			if sm.WorkerPolicy != nil && !slices.Contains(sm.WorkerPolicy.ToolNames, verb.tool) {
				return proposal, fmt.Errorf("tool %q exceeds the seat worker policy", verb.tool)
			}
			for _, name := range policy.MemoryStores {
				if strings.HasPrefix(verb.tool, "work.") && name == sm.PersonalMemory {
					return proposal, fmt.Errorf("work items require shared memory: %q is personal", name)
				}
				if !seatpolicy.Allows(&sm, "memory:"+name, verb.grant) {
					return proposal, fmt.Errorf("seat lacks %q on memory %q", verb.grant, name)
				}
			}
			policy.ToolNames = append(policy.ToolNames, verb.tool)
		}
	}
	slices.Sort(policy.ToolNames)
	slices.Sort(policy.MemoryStores)
	if err := policy.Validate(); err != nil {
		return proposal, err
	}
	return taskPolicyProposal{SeatID: seat.Spec.SeatID, OrganizationID: seat.Spec.OrganizationID,
		ConfigRevision: seat.Spec.ConfigRevision, Intent: intent, Policy: policy, PolicyDigest: policy.Digest()}, nil
}

// verifyTaskPolicy compares every field to a fresh proposal derived from the
// operator-supplied intent and the current controller-owned seat. Strict JSON
// validation eliminates duplicate keys before comparison, including nested
// fields. An externally generated proposal receives the same checks.
func verifyTaskPolicy(candidate io.Reader, expected taskPolicyProposal) error {
	const maxBytes = 16 << 10
	raw, err := io.ReadAll(io.LimitReader(candidate, maxBytes+1))
	if err != nil {
		return err
	}
	if len(raw) > maxBytes {
		return errors.New("proposal exceeds 16 KiB")
	}
	schema, err := runtimeapi.CompileToolArguments(`{"type":"object"}`)
	if err != nil {
		return err
	}
	if err := runtimeapi.ValidateToolArguments(schema, raw); err != nil {
		return errors.New("invalid or ambiguous proposal JSON")
	}
	expectedBytes, err := json.Marshal(expected)
	if err != nil {
		return err
	}
	// Re-encode as maps to ignore property order and whitespace, preserving
	// exact field names, types and array ordering in the reviewed artifact.
	canonical := func(raw []byte) ([]byte, error) {
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, err
		}
		return json.Marshal(m)
	}
	got, err := canonical(raw)
	if err != nil {
		return err
	}
	want, err := canonical(expectedBytes)
	if err != nil {
		return err
	}
	if !bytes.Equal(got, want) {
		return errors.New("proposal differs from the current seat, operator intent, or derived policy")
	}
	return nil
}

func runTaskPolicy(args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 || (args[0] != "propose" && args[0] != "verify") {
		return errors.New("usage: orgctl policy propose|verify --context CTX --namespace NS --name ORG --seat KEY --intent TEXT [--candidate FILE|-]")
	}
	fs := flag.NewFlagSet("policy "+args[0], flag.ContinueOnError)
	config := fs.String("kubeconfig", "", "kubeconfig path")
	contextName := fs.String("context", os.Getenv("STEADMESH_KUBE_CONTEXT"), "Kubernetes context")
	ns := fs.String("namespace", "", "organisation namespace")
	org := fs.String("name", "", "organisation name")
	seatKey := fs.String("seat", "", "stable seat key")
	intent := fs.String("intent", "", "controlled English task permissions")
	emit := fs.String("emit", "task", "verify: output task request fragment (task) or operator seat declaration fragment (seat)")
	path := fs.String("candidate", "", "verify: candidate JSON file, or - for stdin")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 || *contextName == "" || *ns == "" || *org == "" || *seatKey == "" || *intent == "" {
		return errors.New("policy requires --context, --namespace, --name, --seat and --intent")
	}
	if (args[0] == "verify") != (*path != "") {
		return errors.New("--candidate is required for policy verify and unavailable for policy propose")
	}
	if (*emit != "task" && *emit != "seat") || (args[0] != "verify" && *emit != "task") {
		return errors.New("--emit accepts task or seat for policy verify")
	}
	client, err := newClient(*config, *contextName)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	seat, err := resolveSeat(ctx, client, seatOptions{namespace: *ns, organization: *org, key: *seatKey})
	if err != nil {
		return err
	}
	sm, err := readTaskPolicySeat(ctx, client, seat)
	if err != nil {
		return err
	}
	proposal, err := proposeTaskPolicy(seat, sm, *intent)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if args[0] == "propose" {
		return enc.Encode(proposal)
	}
	source := stdin
	if *path != "-" {
		file, err := os.Open(*path)
		if err != nil {
			return err
		}
		defer file.Close()
		source = file
	}
	if err := verifyTaskPolicy(source, proposal); err != nil {
		return err
	}
	field := "execution_policy"
	if *emit == "seat" {
		field = "worker_policy"
	}
	return enc.Encode(map[string]runtimeapi.TaskExecutionPolicy{field: proposal.Policy})
}
