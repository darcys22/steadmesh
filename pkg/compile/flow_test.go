package compile_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/darcys22/steadmesh/pkg/compile"
	"github.com/darcys22/steadmesh/pkg/spec"
)

func compartmentSpec(t *testing.T) spec.OrganizationSpec {
	t.Helper()
	s, _ := load(t, filepath.Join(fixtures, "valid", "representative_and_worker.yaml"))
	delete(s.MessageRoutes, "rep_to_reviewer")
	s.FlowCompartments = map[string]string{
		"seat:reviewer": "engineering", "team:engineering": "engineering",
		"memory:reviewer": "engineering", "memory:engineering": "engineering",
		"connection:tracker": "engineering",
	}
	return s
}

func TestFlowCompartmentsResolvedGraph(t *testing.T) {
	s := compartmentSpec(t)
	m, err := compile.Compile(s, compile.DefaultCatalog())
	if err != nil {
		t.Fatal(err)
	}
	if m.Seats["reviewer"].FlowCompartment != "engineering" || m.Seats["representative_sean"].FlowCompartment != "" {
		t.Fatal("incorrect resolved compartments")
	}
	cases := map[string]func(*spec.OrganizationSpec){
		"one way route": func(s *spec.OrganizationSpec) {
			s.MessageRoutes["oneway"] = spec.MessageRoute{From: "seat:representative_sean", To: "seat:reviewer"}
		},
		"implicit private memory": func(s *spec.OrganizationSpec) { delete(s.FlowCompartments, "memory:reviewer") },
		"team membership":         func(s *spec.OrganizationSpec) { delete(s.FlowCompartments, "team:engineering") },
		"read by public seat": func(s *spec.OrganizationSpec) {
			s.Grants["read"] = spec.Grant{Subject: "seat:representative_sean", Resource: "memory:engineering", Operations: []string{"read"}}
		},
		"unknown label":   func(s *spec.OrganizationSpec) { s.FlowCompartments["memory:typo"] = "engineering" },
		"invalid label":   func(s *spec.OrganizationSpec) { s.FlowCompartments["seat:reviewer"] = "" },
		"channel binding": func(s *spec.OrganizationSpec) { s.FlowCompartments["binding:sean"] = "engineering" },
		"tracker export": func(s *spec.OrganizationSpec) {
			s.WorkPublication = &spec.WorkPublication{Stores: []string{"organisation"}, Connection: "tracker"}
		},
		"credential alias": func(s *spec.OrganizationSpec) { s.Connections["tracker_copy"] = s.Connections["tracker"] },
		"gateway": func(s *spec.OrganizationSpec) {
			s.AccessProfiles = map[string]spec.AccessProfile{"net": {Egress: &spec.EgressAccess{Hosts: []string{"example.com"}}}}
			seat := s.Seats["reviewer"]
			seat.AccessProfiles = []string{"net"}
			s.Seats["reviewer"] = seat
		},
	}
	for key, change := range cases {
		t.Run(key, func(t *testing.T) {
			s := compartmentSpec(t)
			change(&s)
			if _, err := compile.Compile(s, compile.DefaultCatalog()); err == nil || !strings.Contains(err.Error(), "flow_compartments") {
				t.Fatalf("expected flow_compartments rejection, got %v", err)
			}
		})
	}
}

func TestFlowCompartmentsCheckAllFallbacks(t *testing.T) {
	s := startupFallbackSpec(t)
	s.FlowCompartments = map[string]string{"connection:selfhosted": "restricted"}
	if _, err := compile.Compile(s, compile.DefaultCatalog()); err == nil || !strings.Contains(err.Error(), "flow_compartments") {
		t.Fatalf("expected fallback rejection, got %v", err)
	}
}

func TestFlowCompartmentsGeneratedPoolSeat(t *testing.T) {
	s := nativePoolSpec(t)
	s.FlowCompartments = map[string]string{"team:pool_team": "restricted"}
	sm, err := compile.CompilePoolSeat(s, compile.DefaultCatalog(), "pool_team", "builder", "pool_generated")
	if err != nil || sm.FlowCompartment != "restricted" {
		t.Fatalf("generated seat classification: %+v, %v", sm, err)
	}
	if _, ok := s.FlowCompartments["seat:pool_generated"]; ok {
		t.Fatal("mutated caller spec")
	}
}
