package main

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/darcys22/steadmesh/pkg/compile"
	"github.com/darcys22/steadmesh/pkg/spec"
	"github.com/darcys22/steadmesh/runtime/kube"
)

func TestTaskPolicyProposalAndVerification(t *testing.T) {
	_, _, seat := seatFixture(t)
	sm := compile.SeatManifest{}
	sm.Capabilities = []compile.Capability{
		{Resource: "memory:notes", Operations: []string{"read", "search"}},
		{Resource: "memory:team", Operations: []string{"read"}},
		{Resource: "memory:team", Operations: []string{"history", "search"}},
	}
	p, err := proposeTaskPolicy(seat, sm, "Search records and read records in team, notes.")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.Policy.ToolNames, []string{"memory.read", "memory.search"}) || !slices.Equal(p.Policy.MemoryStores, []string{"notes", "team"}) || p.PolicyDigest != p.Policy.Digest() {
		t.Fatalf("unexpected generated scope %+v", p)
	}
	out, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := verifyTaskPolicy(bytes.NewReader(out), p); err != nil {
		t.Fatal(err)
	}
	for name, replace := range map[string][2]string{
		"wrong seat":       {"seat-id", "replacement-seat"},
		"stale revision":   {"config-3", "config-2"},
		"other digest":     {p.PolicyDigest, "forged"},
		"added store":      {`"notes",`, `"notes", "billing",`},
		"substituted tool": {`"memory.search"`, `"memory.history"`},
		"duplicate key":    {`"seat_id":`, `"seat_id":"replacement-seat","seat_id":`},
		"nested duplicate": {`"tool_names":`, `"tool_names":["memory.history"],"tool_names":`},
		"unknown field":    {`"intent":`, `"limits":null,"intent":`},
	} {
		t.Run(name, func(t *testing.T) {
			raw := strings.Replace(string(out), replace[0], replace[1], 1)
			if err := verifyTaskPolicy(strings.NewReader(raw), p); err == nil {
				t.Fatal("accepted altered proposal")
			}
		})
	}
	scoped, err := proposeTaskPolicy(seat, sm, "Read records in team")
	if err != nil {
		t.Fatal(err)
	}
	if err := verifyTaskPolicy(bytes.NewReader(out), scoped); err == nil {
		t.Fatal("accepted a proposal derived from a different operator intent")
	}
}

func TestTaskPolicyProposerRejectsUnrepresentableIntent(t *testing.T) {
	_, _, seat := seatFixture(t)
	sm := compile.SeatManifest{}
	sm.Capabilities = []compile.Capability{{Resource: "memory:eng", Operations: []string{"read"}}}
	for _, intent := range []string{
		"Read records in eng, *", "Read records in all stores", "Read records except private in eng",
		"Search records in eng", "Read records in billing", "Read records in eng and search records in eng",
		"Read records in eng, eng", "Read records in ENG", "Read records and post to Slack in eng",
		"Use no tools. Read records in eng", "List records and list records in eng",
	} {
		if _, err := proposeTaskPolicy(seat, sm, intent); err == nil {
			t.Errorf("accepted %q", intent)
		}
	}
	p, err := proposeTaskPolicy(seat, sm, "Use no tools.")
	if err != nil || len(p.Policy.ToolNames) != 0 || len(p.Policy.MemoryStores) != 0 {
		t.Fatalf("unexpected empty policy: %+v %v", p, err)
	}
}

func TestTaskPolicyHonoursOperatorCeiling(t *testing.T) {
	_, _, seat := seatFixture(t)
	sm := compile.SeatManifest{Capabilities: []compile.Capability{
		{Resource: "memory:eng", Operations: []string{"read", "search"}},
		{Resource: "memory:billing", Operations: []string{"read"}},
	}, WorkerPolicy: &spec.WorkerPolicy{ToolNames: []string{"memory.read"}, MemoryStores: []string{"eng"}}}
	for _, intent := range []string{"Search records in eng", "Read records in billing"} {
		if _, err := proposeTaskPolicy(seat, sm, intent); err == nil {
			t.Fatalf("generated policy above operator ceiling for %q", intent)
		}
	}
	if _, err := proposeTaskPolicy(seat, sm, "Read records in eng"); err != nil {
		t.Fatal(err)
	}
}

func TestTaskPolicyRequiresMatchingPublishedManifest(t *testing.T) {
	_, _, seat := seatFixture(t)
	seat.Spec.ManifestConfigMap = "manifest"
	sm := compile.SeatManifest{Key: seat.Spec.SeatKey, ConfigRevision: seat.Spec.ConfigRevision}
	b, err := json.Marshal(sm)
	if err != nil {
		t.Fatal(err)
	}
	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "manifest", Namespace: seat.Namespace, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(seat, seat.GroupVersionKind())}, Annotations: map[string]string{kube.AnnotationConfigRevision: sm.ConfigRevision}},
		Data:       map[string]string{kube.ManifestFile: string(b)},
	}
	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	client := fake.NewClientBuilder().WithScheme(scheme).WithObjects(cm).Build()
	if _, err := readTaskPolicySeat(context.Background(), client, seat); err != nil {
		t.Fatal(err)
	}
	seat.Spec.ConfigRevision = "new-revision"
	if _, err := readTaskPolicySeat(context.Background(), client, seat); err == nil {
		t.Fatal("accepted old manifest after revision change")
	}
	seat.Spec.ConfigRevision = sm.ConfigRevision
	seat.Spec.SeatKey = "other"
	if _, err := readTaskPolicySeat(context.Background(), client, seat); err == nil {
		t.Fatal("accepted another seat's manifest")
	}
}
