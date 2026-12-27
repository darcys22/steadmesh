package connections

import (
	"context"
	"errors"
	"time"

	"github.com/darcys22/steadmesh/pkg/compile"
	"github.com/darcys22/steadmesh/pkg/runtimeapi"
	"github.com/darcys22/steadmesh/services/store"
)

// ComponentStore exposes only the committed organisation manifests and
// verification snapshots needed by an independently running component.
type ComponentStore interface {
	ActiveOrganizations(context.Context) ([]string, error)
	Organization(context.Context, string) (*store.Organization, error)
	RecordComponentVerification(context.Context, string, string, string, runtimeapi.VerifyResponse) error
	ComponentVerification(context.Context, string, string, string, time.Duration) (runtimeapi.VerifyResponse, error)
}

// ReconcileManifests refreshes adapters from committed definitions. This is
// used by separate connector processes that do not receive controller syncs.
func (m *Manager) ReconcileManifests(ctx context.Context, st ComponentStore) error {
	ids, err := st.ActiveOrganizations(ctx)
	if err != nil {
		return err
	}
	active := make(map[string]bool, len(ids))
	var problems error
	for _, id := range ids {
		active[id] = true
		org, err := st.Organization(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			delete(active, id)
			continue
		}
		if err != nil {
			problems = errors.Join(problems, err)
			continue
		}
		m.SyncManifest(ctx, id, &org.Manifest)
	}
	m.mu.Lock()
	var removed []string
	for id := range m.orgs {
		if !active[id] {
			removed = append(removed, id)
		}
	}
	m.mu.Unlock()
	for _, id := range removed {
		m.Remove(id)
	}
	return problems
}

func (m *Manager) RunManifestSync(ctx context.Context, st ComponentStore, interval time.Duration) {
	if interval <= 0 {
		interval = 2 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if err := m.ReconcileManifests(ctx, st); err != nil && ctx.Err() == nil {
			m.log.Warn("component manifest sync failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// VerifyComponents verifies the adapters owned by this component and publishes
// its current status. Reports are revision-bound and expire if the component
// is scaled down or stopped.
func (m *Manager) VerifyComponents(ctx context.Context, st ComponentStore, adapter string) error {
	ids, err := st.ActiveOrganizations(ctx)
	if err != nil {
		return err
	}
	var problems error
	for _, id := range ids {
		org, err := st.Organization(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			problems = errors.Join(problems, err)
			continue
		}
		report := m.Verify(ctx, id, &org.Manifest)
		err = st.RecordComponentVerification(ctx, id, adapter, org.Manifest.Digest, componentReport(&org.Manifest, report, adapter))
		problems = errors.Join(problems, err)
	}
	return problems
}

func (m *Manager) RunComponentVerification(ctx context.Context, st ComponentStore, adapter string, interval time.Duration) {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if err := m.VerifyComponents(ctx, st, adapter); err != nil && ctx.Err() == nil {
			m.log.Warn("component verification failed", "adapter", adapter, "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func emptyVerifyResponse() runtimeapi.VerifyResponse {
	return runtimeapi.VerifyResponse{
		Connections: map[string]runtimeapi.CheckResult{},
		Ingress:     map[string]runtimeapi.CheckResult{},
		Bindings:    map[string]runtimeapi.CheckResult{},
		Credentials: map[string]runtimeapi.CredentialStatus{},
	}
}

func componentReport(manifest *compile.Manifest, report runtimeapi.VerifyResponse, adapter string) runtimeapi.VerifyResponse {
	out := emptyVerifyResponse()
	for key, c := range manifest.Spec.Connections {
		if c.Adapter != adapter {
			continue
		}
		if v, ok := report.Connections[key]; ok {
			out.Connections[key] = v
		}
		if v, ok := report.Ingress[key]; ok {
			out.Ingress[key] = v
		}
		if v, ok := report.Credentials[key]; ok {
			out.Credentials[key] = v
		}
	}
	for key, b := range manifest.Spec.ChannelBindings {
		if manifest.Spec.Connections[b.Connection].Adapter == adapter {
			if v, ok := report.Bindings[key]; ok {
				out.Bindings[key] = v
			}
		}
	}
	return out
}

// ReadComponentVerification combines only current, fresh reports for the
// named adapter components. A missing report remains missing, not healthy.
func ReadComponentVerification(ctx context.Context, st ComponentStore, orgID string, manifest *compile.Manifest, adapters []string, maxAge time.Duration) (runtimeapi.VerifyResponse, error) {
	if maxAge <= 0 {
		maxAge = 2 * time.Minute
	}
	out := emptyVerifyResponse()
	for _, adapter := range adapters {
		report, err := st.ComponentVerification(ctx, orgID, adapter, manifest.Digest, maxAge)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return out, err
		}
		report = componentReport(manifest, report, adapter)
		for k, v := range report.Connections {
			out.Connections[k] = v
		}
		for k, v := range report.Ingress {
			out.Ingress[k] = v
		}
		for k, v := range report.Bindings {
			out.Bindings[k] = v
		}
		for k, v := range report.Credentials {
			out.Credentials[k] = v
		}
	}
	return out, nil
}
