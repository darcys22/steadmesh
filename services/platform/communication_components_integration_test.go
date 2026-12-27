//go:build integration

package platform_test

import (
	"context"
	"io"
	"log/slog"
	"net/url"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/darcys22/steadmesh/connectors"
	"github.com/darcys22/steadmesh/pkg/spec"
	"github.com/darcys22/steadmesh/services/components"
	"github.com/darcys22/steadmesh/services/connections"
	"github.com/darcys22/steadmesh/services/internal/fakeconn"
	"github.com/darcys22/steadmesh/services/internal/orgfixture"
	"github.com/darcys22/steadmesh/services/platform"
	"github.com/darcys22/steadmesh/services/store"
)

func TestDetachedSlackQueuesUntilWorkerAvailable(t *testing.T) {
	terminal := fakeconn.NewComm(orgfixture.UserB)
	e := newEnvWith(t, false, func(o *platform.Options) {
		o.Component = components.Core
		o.ComponentRoutes = components.Routes{components.Slack: &url.URL{Scheme: "http", Host: "slack.invalid"}}
		o.Factories.Communication["terminal"] = terminal.Factory()
	})
	s := orgfixture.Spec()
	s.Connections["terminal"] = spec.Connection{Adapter: "terminal", SecretRef: "k8s:terminal"}
	s.ChannelBindings["bob"] = spec.ChannelBinding{Connection: "terminal", ExternalUserID: orgfixture.UserB, Seat: "rep_b"}
	e.sync(s)
	a, b := e.seat("rep_a"), e.seat("rep_b")
	a.mustTool("messages.reply", map[string]any{"binding": "alice", "body": "while Slack stopped"})
	b.mustTool("messages.reply", map[string]any{"binding": "bob", "body": "local terminal"})
	waitSent := func(c *fakeconn.Comm, want string) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); ; {
			got := c.Sent()
			if len(got) == 1 && got[0].Text == want {
				return
			}
			if len(got) > 1 || time.Now().After(deadline) {
				t.Fatalf("wanted exactly one %q, got %+v", want, got)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	waitSent(terminal, "local terminal")
	if ok, _ := e.comm.Healthy(); ok || len(e.comm.Sent()) != 0 {
		t.Fatalf("core ran detached Slack adapter: %v %+v", ok, e.comm.Sent())
	}
	start := func() (*fakeconn.Comm, func()) {
		t.Helper()
		ctx, cancel := context.WithCancel(context.Background())
		st, err := store.Open(ctx, e.dbURL)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		comm := fakeconn.NewComm(orgfixture.UserA)
		p := platform.New(ctx, platform.Options{
			Component: components.Slack, Store: st, Auth: e.auth, Secrets: &fakeconn.Secrets{},
			Registry: prometheus.NewRegistry(), Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
			Interval:  50 * time.Millisecond,
			Factories: connections.Factories{Communication: map[string]func(connectors.Config) (connectors.Communication, error){"slack": comm.Factory()}},
		})
		if err := p.Start(ctx); err != nil {
			cancel()
			st.Close()
			t.Fatal(err)
		}
		return comm, func() {
			cancel()
			p.Wait()
			st.Close()
		}
	}
	slack, stop := start()
	waitSent(slack, "while Slack stopped")
	stop()
	a.mustTool("messages.reply", map[string]any{"binding": "alice", "body": "during restart"})
	time.Sleep(100 * time.Millisecond)
	if len(e.comm.Sent()) != 0 || len(slack.Sent()) != 1 {
		t.Fatalf("stopped Slack consumed queued reply")
	}
	restarted, stopRestarted := start()
	defer stopRestarted()
	waitSent(restarted, "during restart")
}
