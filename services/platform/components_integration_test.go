//go:build integration

package platform_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/darcys22/steadmesh/pkg/runtimeapi"
	"github.com/darcys22/steadmesh/services/components"
	"github.com/darcys22/steadmesh/services/internal/orgfixture"
	"github.com/darcys22/steadmesh/services/platform"
	"github.com/darcys22/steadmesh/services/store"
)

type componentSlot struct {
	handler atomic.Pointer[http.Handler]
	srv     *httptest.Server
	stop    func()
}

func newComponentSlot(t *testing.T) *componentSlot {
	slot := &componentSlot{}
	slot.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if active := slot.handler.Load(); active != nil {
			(*active).ServeHTTP(w, r)
			return
		}
		http.Error(w, "component stopped", http.StatusServiceUnavailable)
	}))
	t.Cleanup(func() {
		slot.srv.Close()
		slot.pause()
	})
	return slot
}

func (s *componentSlot) pause() {
	s.handler.Store(nil)
	if s.stop != nil {
		s.stop()
		s.stop = nil
	}
}

func (s *componentSlot) start(t *testing.T, e *env, role components.Role, configure ...func(*platform.Options)) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	st, err := store.Open(ctx, e.dbURL)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	opts := platform.Options{Store: st, Auth: e.auth, Component: role,
		Registry: prometheus.NewRegistry(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	for _, f := range configure {
		f(&opts)
	}
	p := platform.New(ctx, opts)
	if err := p.Start(ctx); err != nil {
		cancel()
		p.Wait()
		st.Close()
		t.Fatal(err)
	}
	handler := p.Handler
	s.handler.Store(&handler)
	s.stop = func() { cancel(); p.Wait(); st.Close() }
}

func TestIndependentComponentsPreserveCollaboration(t *testing.T) {
	roles := []components.Role{components.Board, components.Tasks, components.Memory, components.Messages, components.Delegation}
	slots := map[components.Role]*componentSlot{}
	routes := components.Routes{}
	for _, role := range roles {
		slots[role] = newComponentSlot(t)
		routes[role], _ = url.Parse(slots[role].srv.URL)
	}
	e := newEnvWith(t, false, func(o *platform.Options) { o.ComponentRoutes = routes })
	e.sync(orgfixture.Spec())
	for _, role := range roles {
		slots[role].start(t, e, role)
	}
	lead := e.seat("lead")
	eng := e.seat("engineer")
	post := lead.mustTool("board.post", map[string]any{"store": "engineering", "request_id": uuid.NewString(), "subject": "Checkpoint design", "body": "Keep the lineage durable."})
	postID := post["post_id"].(string)
	eng.mustTool("board.reply", map[string]any{"thread_id": postID, "request_id": uuid.NewString(), "body": "Verified across restart."})
	lead.mustTool("memory.write", map[string]any{"store": "engineering", "path": "notes/architecture.md", "text": "persistent notes"})
	item := lead.mustTool("work.create", map[string]any{"store": "engineering", "objective": "Review the benchmark"})
	lead.mustTool("messages.send", map[string]any{"to": "engineer", "body": "Check the board", "wake": false})
	if status, body := lead.do("GET", runtimeapi.PathTaskRuns, nil); status != http.StatusOK {
		t.Fatalf("delegation API: %d %s", status, body)
	}

	slots[components.Memory].pause()
	slots[components.Tasks].pause()
	slots[components.Messages].pause()
	slots[components.Delegation].pause()

	for name, args := range map[string]map[string]any{
		"memory.write":  {"store": "engineering", "path": "notes/absent.md", "text": "must not fall back"},
		"work.create":   {"store": "engineering", "objective": "must not fall back"},
		"messages.send": {"to": "engineer", "body": "must not fall back", "wake": false},
	} {
		raw, _ := json.Marshal(args)
		if status, body := lead.do("POST", runtimeapi.PathToolCall+name, runtimeapi.ToolCallRequest{Arguments: raw}); status != http.StatusServiceUnavailable {
			t.Fatalf("%s must fail closed: %d %s", name, status, body)
		}
	}
	if status, body := lead.do("GET", runtimeapi.PathTaskRuns, nil); status != http.StatusServiceUnavailable {
		t.Fatalf("delegation API must fail closed: %d %s", status, body)
	}
	found := eng.mustTool("board.search", map[string]any{"query": "lineage", "store": "engineering"})
	if len(found["posts"].([]any)) != 1 {
		t.Fatalf("board unavailable or missing: %v", found)
	}
	slots[components.Board].pause()
	slots[components.Board].start(t, e, components.Board)
	thread := eng.mustTool("board.thread", map[string]any{"thread_id": postID})
	if len(thread["posts"].([]any)) != 2 {
		t.Fatalf("board data lost after restart: %v", thread)
	}

	slots[components.Tasks].start(t, e, components.Tasks)
	slots[components.Memory].start(t, e, components.Memory)
	if got := lead.mustTool("work.get", map[string]any{"work_id": item["work_id"]}); got["objective"] != "Review the benchmark" {
		t.Fatalf("task data lost: %v", got)
	}
	if got := eng.mustTool("memory.read", map[string]any{"store": "engineering", "path": "notes/architecture.md"}); got["text"] != "persistent notes" {
		t.Fatalf("memory data lost: %v", got)
	}

	// The board endpoint is not an unrestricted copy of the core.
	req, _ := http.NewRequest("GET", slots[components.Board].srv.URL+runtimeapi.PathTools, nil)
	req.Header.Set("Authorization", "Bearer "+lead.token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var tools []runtimeapi.ToolDescriptor
	if err := json.NewDecoder(resp.Body).Decode(&tools); err != nil {
		t.Fatal(err)
	}
	if len(tools) == 0 {
		t.Fatal("no board tools advertised")
	}
	for _, tool := range tools {
		if components.ToolRole(tool.Name) != components.Board {
			t.Fatalf("unexpected tool %s", tool.Name)
		}
	}
	req, _ = http.NewRequest("GET", slots[components.Board].srv.URL+runtimeapi.PathTaskRuns, nil)
	req.Header.Set("Authorization", "Bearer "+lead.token)
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusNotFound {
		t.Fatalf("unexpected delegation endpoint on board: %d", r.StatusCode)
	}
}
