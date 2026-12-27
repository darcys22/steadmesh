package connections_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/darcys22/steadmesh/connectors"
	"github.com/darcys22/steadmesh/pkg/compile"
	"github.com/darcys22/steadmesh/pkg/runtimeapi"
	"github.com/darcys22/steadmesh/pkg/spec"
	"github.com/darcys22/steadmesh/services/connections"
	"github.com/darcys22/steadmesh/services/internal/fakeconn"
	"github.com/darcys22/steadmesh/services/internal/orgfixture"
	"github.com/darcys22/steadmesh/services/store"
)

type componentStore struct {
	org    *store.Organization
	report map[string]runtimeapi.VerifyResponse
	digest string
}

func (s *componentStore) ActiveOrganizations(context.Context) ([]string, error) {
	if s.org == nil {
		return nil, nil
	}
	return []string{s.org.ID}, nil
}

func (s *componentStore) Organization(context.Context, string) (*store.Organization, error) {
	if s.org == nil {
		return nil, store.ErrNotFound
	}
	return s.org, nil
}

func (s *componentStore) RecordComponentVerification(_ context.Context, _, adapter, digest string, report runtimeapi.VerifyResponse) error {
	s.report[adapter], s.digest = report, digest
	return nil
}
func (s *componentStore) ComponentVerification(_ context.Context, _, adapter, digest string, _ time.Duration) (runtimeapi.VerifyResponse, error) {
	v, ok := s.report[adapter]
	if !ok || digest != s.digest {
		return runtimeapi.VerifyResponse{}, store.ErrNotFound
	}
	return v, nil
}

func TestComponentsReconcileIndependently(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	specification := orgfixture.Spec()
	specification.Connections["slack"] = spec.Connection{Adapter: "slack", AccountID: orgfixture.Account, SecretRef: "k8s:slack"}
	specification.Connections["term"] = spec.Connection{Adapter: "terminal", SecretRef: "k8s:term"}
	specification.ChannelBindings["bob"] = spec.ChannelBinding{Connection: "term", ExternalUserID: orgfixture.UserB, Seat: "rep_b"}
	manifest := orgfixture.Compile(t, specification)
	st := &componentStore{org: &store.Organization{ID: "org", Manifest: *manifest}, report: map[string]runtimeapi.VerifyResponse{}}
	slack, terminal := fakeconn.NewComm(orgfixture.UserA), fakeconn.NewComm(orgfixture.UserB)
	sinks := func(string) connectors.IngressSink { return nopSink{} }
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	core := connections.New(ctx, connections.Options{
		Factories: connections.Factories{Communication: map[string]func(connectors.Config) (connectors.Communication, error){
			"slack": func(connectors.Config) (connectors.Communication, error) {
				t.Fatal("core constructed detached Slack adapter")
				return nil, nil
			},
			"terminal": terminal.Factory(),
		}}, IncludeAdapter: func(a string) bool { return a != "slack" },
		Secrets: &fakeconn.Secrets{}, Sinks: sinks, Log: quiet,
		RemoteVerify: func(ctx context.Context, orgID string, m *compile.Manifest) (runtimeapi.VerifyResponse, error) {
			return connections.ReadComponentVerification(ctx, st, orgID, m, []string{"slack"}, time.Minute)
		},
	})
	defer core.Close()
	worker := connections.New(ctx, connections.Options{
		Factories: connections.Factories{Communication: map[string]func(connectors.Config) (connectors.Communication, error){
			"slack": slack.Factory(),
			"terminal": func(connectors.Config) (connectors.Communication, error) {
				t.Fatal("Slack worker constructed terminal adapter")
				return nil, nil
			},
		}}, IncludeAdapter: func(a string) bool { return a == "slack" },
		Secrets: &fakeconn.Secrets{}, Sinks: sinks, Log: quiet,
	})
	defer worker.Close()
	core.SyncManifest(ctx, "org", manifest)
	if initial := core.Verify(ctx, "org", manifest); initial.Connections["slack"].OK || initial.Ingress["slack"].OK {
		t.Fatalf("missing report treated as healthy: %+v", initial)
	}
	if err := worker.ReconcileManifests(ctx, st); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); {
		if ok, _ := slack.Healthy(); ok {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if err := worker.VerifyComponents(ctx, st, "slack"); err != nil {
		t.Fatal(err)
	}
	got := core.Verify(ctx, "org", manifest)
	if !got.Connections["slack"].OK || !got.Ingress["slack"].OK || !got.Bindings["alice"].OK || !got.Bindings["bob"].OK {
		t.Fatalf("component check lost: %+v", got)
	}
	if _, err := core.Communication("org", "slack"); !errors.Is(err, connections.ErrNotConfigured) {
		t.Fatalf("detached Slack is still local: %v", err)
	}
	if _, err := worker.Communication("org", "term"); !errors.Is(err, connections.ErrNotConfigured) {
		t.Fatalf("terminal is present in Slack worker: %v", err)
	}
	changed := manifest.Spec.Connections["slack"]
	changed.AccountID = "different"
	if _, err := worker.CommunicationForDeclaration("org", "slack", changed); !errors.Is(err, connections.ErrNotConfigured) {
		t.Fatalf("worker returned an adapter for a stale declaration: %v", err)
	}
	manifest.Digest = "new-digest"
	got = core.Verify(ctx, "org", manifest)
	if got.Ingress["slack"].OK || got.Bindings["alice"].OK {
		t.Fatalf("old manifest report treated as current: %+v", got)
	}
	st.org = nil
	if err := worker.ReconcileManifests(ctx, st); err != nil {
		t.Fatal(err)
	}
	if ok, _ := slack.Healthy(); ok {
		t.Fatal("deleted organisation retained an active Slack connection")
	}
}
