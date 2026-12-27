// Package platform assembles the trusted platform service: the runtime API,
// connection manager with ingress loops, outbox dispatcher and background
// scheduler (§3, §13).
package platform

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/darcys22/steadmesh/connectors"
	"github.com/darcys22/steadmesh/pkg/compile"
	"github.com/darcys22/steadmesh/pkg/runtimeapi"
	"github.com/darcys22/steadmesh/services/api"
	"github.com/darcys22/steadmesh/services/auth"
	"github.com/darcys22/steadmesh/services/components"
	"github.com/darcys22/steadmesh/services/connections"
	"github.com/darcys22/steadmesh/services/credentials"
	"github.com/darcys22/steadmesh/services/gateway"
	"github.com/darcys22/steadmesh/services/ingress"
	"github.com/darcys22/steadmesh/services/metrics"
	"github.com/darcys22/steadmesh/services/outbox"
	"github.com/darcys22/steadmesh/services/publisher"
	"github.com/darcys22/steadmesh/services/retirement"
	"github.com/darcys22/steadmesh/services/scheduler"
	"github.com/darcys22/steadmesh/services/store"
	"github.com/darcys22/steadmesh/services/tools"
)

// Options configure a Platform.
type Options struct {
	Component       components.Role
	ComponentRoutes components.Routes
	Store           *store.Store
	Auth            auth.Authenticator
	Factories       connections.Factories
	Secrets         connectors.Secrets
	Registry        *prometheus.Registry
	Log             *slog.Logger
	// Interval is the period of the scheduler and outbox loops.
	Interval time.Duration
	// RetryBackoff is the first delay before retrying a retryable connector call.
	RetryBackoff time.Duration
	// Console serves the read-only console API; Auth must accept the console
	// identity.
	Console                    bool
	ConsoleProjectCompartments []string
	ConsoleReviewPrivateChats  bool
	// Credential refresh policy; zero values take the connections defaults.
	CredentialRefresh  time.Duration
	CredentialGrace    time.Duration
	CredentialMaxStale time.Duration
	// CredentialLedgerKey encrypts issued sandbox tokens in the durable ledger.
	// Empty disables sandbox credential delivery, not broker operations.
	CredentialLedgerKey []byte
	// RetirementGrace bounds the wind-down of a seat removed from the
	// declaration; zero takes store.DefaultRetirementGrace. Negative retires
	// removed seats at once (still handing back what they held).
	RetirementGrace time.Duration
}

// Platform is a running platform service.
type Platform struct {
	Handler        http.Handler
	MetricsHandler http.Handler
	Connections    *connections.Manager
	Credentials    *credentials.Registry

	opts    Options
	metrics *metrics.Metrics
	wg      sync.WaitGroup
}

// New wires the platform. Background work starts with Start and stops when
// ctx is cancelled.
func New(ctx context.Context, o Options) *Platform {
	if o.Interval == 0 {
		o.Interval = 2 * time.Second
	}
	if o.RetryBackoff == 0 {
		o.RetryBackoff = 200 * time.Millisecond
	}
	switch {
	case o.RetirementGrace == 0:
		o.RetirementGrace = store.DefaultRetirementGrace
	case o.RetirementGrace < 0:
		o.RetirementGrace = 0
	}
	m := metrics.New(o.Registry)
	sinks := func(orgID string) connectors.IngressSink {
		return &ingress.Sink{OrganizationID: orgID, Store: o.Store, Metrics: m, Log: o.Log}
	}
	connectionOptions := connections.Options{Factories: o.Factories, Secrets: o.Secrets, Sinks: sinks, Log: o.Log,
		RefreshInterval: o.CredentialRefresh, Grace: o.CredentialGrace, MaxStale: o.CredentialMaxStale}
	if o.Component.IsCore() {
		adapters := remoteAdapters(o.ComponentRoutes)
		if len(adapters) > 0 {
			connectionOptions.IncludeAdapter = func(adapter string) bool {
				return o.ComponentRoutes[components.AdapterRole(adapter)] == nil
			}
			connectionOptions.RemoteVerify = func(ctx context.Context, orgID string, manifest *compile.Manifest) (runtimeapi.VerifyResponse, error) {
				return connections.ReadComponentVerification(ctx, o.Store, orgID, manifest, adapters, 2*time.Minute)
			}
		}
	} else if adapter := o.Component.Adapter(); adapter != "" {
		connectionOptions.IncludeAdapter = func(value string) bool { return value == adapter }
	} else {
		connectionOptions.Secrets = nil
		connectionOptions.IncludeAdapter = func(string) bool { return false }
	}
	conns := connections.New(ctx, connectionOptions)
	gw := &gateway.Gateway{Ledger: o.Store, Trackers: conns, Metrics: m, Log: o.Log, Attempts: 3, Backoff: o.RetryBackoff}
	reg := tools.New(tools.Deps{Store: o.Store, Gateway: gw, Metrics: m, Log: o.Log})
	creds := &credentials.Registry{Connections: conns, Ledger: o.Store, EncryptionKey: o.CredentialLedgerKey, Log: o.Log}
	scrape := http.NewServeMux()
	scrape.Handle("GET /metrics", promhttp.HandlerFor(o.Registry, promhttp.HandlerOpts{}))
	return &Platform{
		MetricsHandler: scrape,
		Handler: api.New(api.Config{Store: o.Store, Auth: o.Auth, Tools: reg, Connections: conns, Metrics: m,
			Credentials: creds, Log: o.Log, Console: o.Console, RetirementGrace: o.RetirementGrace,
			Component: o.Component, ComponentRoutes: o.ComponentRoutes,
			ConsoleProjectCompartments: o.ConsoleProjectCompartments, ConsoleReviewPrivateChats: o.ConsoleReviewPrivateChats}),
		Connections: conns,
		Credentials: creds,
		opts:        o,
		metrics:     m,
	}
}

// Start restores the adapters of every active organisation (so ingress
// resumes after a restart, A20) and starts the background loops.
func (p *Platform) Start(ctx context.Context) error {
	if !p.opts.Component.IsCore() {
		if adapter := p.opts.Component.Adapter(); adapter != "" {
			if err := p.Connections.ReconcileManifests(ctx, p.opts.Store); err != nil {
				return err
			}
			p.wg.Go(func() { p.Connections.RunManifestSync(ctx, p.opts.Store, p.opts.Interval) })
			p.wg.Go(func() { p.Connections.RunComponentVerification(ctx, p.opts.Store, adapter, 30*time.Second) })
			disp := &outbox.Dispatcher{Store: p.opts.Store, Comms: p.Connections, Metrics: p.metrics, Log: p.opts.Log,
				Interval: p.opts.Interval, AdapterTypes: []string{adapter}}
			p.wg.Go(func() { disp.Run(ctx) })
		}
		return nil
	}
	ids, err := p.opts.Store.ActiveOrganizations(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		org, err := p.opts.Store.Organization(ctx, id)
		if err != nil {
			return err
		}
		p.Connections.SyncManifest(ctx, id, &org.Manifest)
	}
	// Reconcile immediately in the background, then after every interval.
	// Pending state is already durable. Provider outages must not delay API
	// startup while a backlog of tokens waits for remote revocation.
	p.wg.Go(func() {
		p.reconcileCredentials(ctx)
		ticker := time.NewTicker(p.opts.Interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				p.reconcileCredentials(ctx)
			}
		}
	})
	loop := &scheduler.Loop{Store: p.opts.Store, Metrics: p.metrics, Log: p.opts.Log, Interval: p.opts.Interval}
	disp := &outbox.Dispatcher{Store: p.opts.Store, Comms: p.Connections, Metrics: p.metrics, Log: p.opts.Log, Interval: p.opts.Interval}
	if len(remoteAdapters(p.opts.ComponentRoutes)) > 0 {
		disp.AdapterTypes = []string{}
		for adapter := range p.opts.Factories.Communication {
			if p.opts.ComponentRoutes[components.AdapterRole(adapter)] == nil {
				disp.AdapterTypes = append(disp.AdapterTypes, adapter)
			}
		}
	}
	p.wg.Go(func() { loop.Run(ctx) })
	p.wg.Go(func() { disp.Run(ctx) })
	ret := &retirement.Loop{Store: p.opts.Store, Credentials: p.Credentials, Metrics: p.metrics, Log: p.opts.Log, Interval: p.opts.Interval}
	p.wg.Go(func() { ret.Run(ctx) })
	pub := &publisher.Publisher{Store: p.opts.Store, Trackers: p.Connections, Log: p.opts.Log, Interval: p.opts.Interval}
	p.wg.Go(func() { pub.Run(ctx) })
	return nil
}

// Wait blocks until the background loops and ingress loops have stopped.
func (p *Platform) Wait() {
	p.wg.Wait()
	p.Connections.Close()
}

func (p *Platform) reconcileCredentials(ctx context.Context) {
	for _, result := range p.Credentials.Sweep(ctx) {
		if result.Err != nil {
			p.opts.Log.Warn("credential revocation reconciliation incomplete; pending work will retry", "seat", result.Seat, "connection", result.Connection)
		}
	}
}

func remoteAdapters(routes components.Routes) []string {
	var out []string
	for _, role := range []components.Role{components.Slack, components.HumanChat} {
		if routes[role] != nil {
			out = append(out, role.Adapter())
		}
	}
	return out
}
