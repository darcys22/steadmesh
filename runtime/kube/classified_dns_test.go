package kube

import (
	"context"
	"slices"
	"testing"

	"github.com/darcys22/steadmesh/api/v1alpha1"
	"github.com/darcys22/steadmesh/pkg/access"
	"github.com/darcys22/steadmesh/pkg/runtimeapi"
	seatruntime "github.com/darcys22/steadmesh/runtime"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
)

func TestClassifiedPodDNS(t *testing.T) {
	s := testSeat()
	s.Manifest.FlowCompartment = "private"
	// Even a stale manifest with excess network grants stays platform-only.
	s.Manifest.Access = &access.SeatAccess{
		Egress:  []access.EgressRule{{Host: "example.com", Ports: []int{443}}},
		Network: []access.NetworkRule{{CIDR: "10.0.0.0/8", Protocol: "tcp"}},
	}
	o := testOptions()
	o.EgressURL = "http://egress.example:3128"
	o.PlatformURL = "https://localhost:8080"
	if _, err := RenderStatefulSet(s, o, 1); err == nil {
		t.Fatal("classified hostname rendered without a pinned address")
	}
	b := New(nil, nil, o)
	pinned, err := b.WorkloadOptions(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	sts, err := RenderStatefulSet(s, pinned, 1)
	if err != nil {
		t.Fatal(err)
	}
	worker, _, workerPolicy, err := RenderTaskWorker(s, runtimeapi.TaskRun{ID: "child", ServiceAccount: "child"}, pinned)
	if err != nil {
		t.Fatal(err)
	}
	probe := RenderProbePod(seatruntime.EnforcementProbe{Seat: s}, pinned)
	for _, p := range []corev1.PodSpec{sts.Spec.Template.Spec, worker.Spec, probe.Spec} {
		if p.DNSPolicy != corev1.DNSNone || p.DNSConfig == nil || !slices.Equal(p.DNSConfig.Nameservers, []string{"127.0.0.1"}) {
			t.Fatalf("unexpected DNS configuration: %s %+v", p.DNSPolicy, p.DNSConfig)
		}
		if len(p.HostAliases) == 0 || !slices.Equal(p.HostAliases[0].Hostnames, []string{"localhost"}) {
			t.Fatalf("platform endpoint not pinned: %+v", p.HostAliases)
		}
	}
	for _, np := range []*networkingv1.NetworkPolicy{RenderNetworkPolicy(s, pinned), workerPolicy} {
		if len(np.Spec.Egress) != 1 || len(np.Spec.Ingress) != 0 {
			t.Fatalf("expected platform-only policy: %+v", np.Spec)
		}
		r := np.Spec.Egress[0]
		if len(r.To) != 1 || r.To[0].PodSelector.MatchLabels[v1alpha1.LabelComponent] != ComponentPlatform ||
			r.To[0].NamespaceSelector.MatchLabels["kubernetes.io/metadata.name"] != o.ControlPlaneNamespace ||
			len(r.Ports) != 1 || *r.Ports[0].Protocol != corev1.ProtocolTCP || r.Ports[0].Port.IntValue() != int(PlatformPort) {
			t.Fatalf("unexpected classified peer/port: %+v", r)
		}
	}
	for _, p := range []corev1.PodSpec{sts.Spec.Template.Spec, worker.Spec} {
		env := p.Containers[0].Env
		if !slices.ContainsFunc(env, func(e corev1.EnvVar) bool { return e.Name == "STEADMESH_PLATFORM_URL" && e.Value == o.PlatformURL }) ||
			!slices.ContainsFunc(env, func(e corev1.EnvVar) bool { return e.Name == "STEADMESH_EGRESS_URL" && e.Value == "" }) {
			t.Fatalf("unexpected endpoints: %+v", env)
		}
	}
	o.PlatformURL = "http://[fd00::1]:8080"
	if _, err := RenderStatefulSet(s, o, 1); err != nil {
		t.Fatalf("IP literal should need no alias: %v", err)
	}
}
