package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/darcys22/steadmesh/services/internal/orgfixture"
	"github.com/darcys22/steadmesh/services/metrics"
	"github.com/darcys22/steadmesh/services/store"
)

func TestReferenceMonitorRejectsBeforeHandler(t *testing.T) {
	r := New(Deps{Metrics: metrics.NewUnregistered()})
	m := orgfixture.Manifest(t)
	c := &Call{Seat: &store.Seat{Manifest: m.Seats["lead"]}, Org: &store.Organization{Manifest: *m}, HasGeneration: true}
	// No store is configured: dispatching any of these requests to a mutating
	// handler would fail. Admission must reject them before any side effects.
	for _, raw := range []string{
		`{"to":"engineer","to":"reviewer","body":"hello"}`,
		`{"TO":"engineer","body":"hello"}`,
		`{"to":"engineer","body":123}`,
		`{"to":"engineer"}`,
		`{"to":"engineer","body":"hello","grant":"admin"}`,
		`{"to":"engineer","body":"hello"} {}`,
	} {
		c.Args = json.RawMessage(raw)
		res, err := r.Call(context.Background(), "messages.send", c)
		if err != nil || !res.IsError {
			t.Fatalf("admitted malformed request %s: %s %v", raw, res.Content, err)
		}
		var failure Error
		if err := json.Unmarshal(res.Content, &failure); err != nil || failure.Code != "invalid" {
			t.Fatalf("unexpected failure: %s", res.Content)
		}
	}
	c.Args = json.RawMessage(`{}`)
	res, err := r.Call(context.Background(), "self", c)
	if err != nil || res.IsError {
		t.Fatalf("valid read rejected: %s %v", res.Content, err)
	}
}

func TestReferenceMonitorRejectsNestedDuplicateKeys(t *testing.T) {
	r := New(Deps{Metrics: metrics.NewUnregistered()})
	m := orgfixture.Manifest(t)
	c := &Call{Seat: &store.Seat{Manifest: m.Seats["lead"]}, Org: &store.Organization{Manifest: *m}, HasGeneration: true,
		Args: json.RawMessage(`{"connection":"tracker","operation":"task.read","params":{"id":"a","id":"b"}}`)}
	res, err := r.Call(context.Background(), "connections.invoke", c)
	if err != nil || !res.IsError {
		t.Fatalf("nested ambiguity admitted: %s %v", res.Content, err)
	}
}

func TestReferenceMonitorAuditDoesNotExposeArguments(t *testing.T) {
	var logs bytes.Buffer
	r := New(Deps{Metrics: metrics.NewUnregistered(), Log: slog.New(slog.NewJSONHandler(&logs, nil))})
	m := orgfixture.Manifest(t)
	c := &Call{Seat: &store.Seat{Manifest: m.Seats["lead"], ID: "seat-a"}, Org: &store.Organization{Manifest: *m}, HasGeneration: true,
		ExecutionID: "execution-a", Args: json.RawMessage(`{"secret":"sensitive-payload"}`)}
	res, err := r.Call(context.Background(), "self", c)
	if err != nil || !res.IsError {
		t.Fatalf("invalid call accepted: %s %v", res.Content, err)
	}
	var event map[string]any
	if err := json.Unmarshal(logs.Bytes(), &event); err != nil {
		t.Fatal(err)
	}
	if event["decision"] != "deny" || event["reason"] != "invalid_arguments" || event["seat_id"] != "seat-a" || event["execution_id"] != "execution-a" {
		t.Fatalf("unexpected admission event: %s", logs.String())
	}
	if strings.Contains(logs.String(), "sensitive-payload") || strings.Contains(string(res.Content), "sensitive-payload") {
		t.Fatal("argument leaked")
	}
}
