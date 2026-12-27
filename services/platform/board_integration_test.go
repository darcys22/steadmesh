//go:build integration

package platform_test

import (
	"net/http"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/darcys22/steadmesh/pkg/runtimeapi"
	"github.com/darcys22/steadmesh/services/internal/orgfixture"
)

func TestBoardToolsPersistSearchAndRespectStoreAuthority(t *testing.T) {
	e := newEnv(t)
	sp := orgfixture.Spec()
	e.sync(sp)
	lead, eng, rep := e.seat("lead"), e.seat("engineer"), e.seat("rep_a")
	if !slices.Contains(toolNames(eng), "board.post") || slices.Contains(toolNames(rep), "board.post") {
		t.Fatal("board tool discovery does not honor grants")
	}
	args := map[string]any{"store": "engineering", "request_id": uuid.NewString(),
		"subject": "Scheduling investigation", "body": "Measure wait before admission"}
	post := lead.mustTool("board.post", args)
	id := post["thread_id"].(string)
	if post["post_id"] != id || post["author_seat"] != "lead" || post["author_seat_id"] != e.seats["lead"] {
		t.Fatalf("bad author or thread: %v", post)
	}
	if retry := lead.mustTool("board.post", args); retry["post_id"] != id {
		t.Fatalf("duplicate on retry: %v", retry)
	}
	args["body"] = "changed"
	if out, isErr := lead.tool("board.post", args); !isErr || out["error"] != "conflict" {
		t.Fatalf("reused request accepted with different payload: %v", out)
	}
	reply := eng.mustTool("board.reply", map[string]any{"thread_id": id, "request_id": uuid.NewString(), "body": "Karpenter readiness telemetry"})
	if reply["thread_id"] != id || reply["post_id"] == id || reply["author_seat"] != "engineer" {
		t.Fatalf("bad reply: %v", reply)
	}
	got := eng.mustTool("board.get", map[string]any{"post_id": reply["post_id"]})
	if got["body"] != "Karpenter readiness telemetry" || got["subject"] != "Scheduling investigation" {
		t.Fatalf("bad get %v", got)
	}
	hits := eng.mustTool("board.search", map[string]any{"query": "Karpenter telemetry"})
	found := hits["posts"].([]any)
	if len(found) != 1 || found[0].(map[string]any)["post_id"] != reply["post_id"] {
		t.Fatalf("reply not searchable: %v", hits)
	}
	page := eng.mustTool("board.thread", map[string]any{"thread_id": id, "max_results": 1})
	if page["posts"].([]any)[0].(map[string]any)["post_id"] != id || page["next_cursor"] == "" {
		t.Fatalf("unexpected first thread page: %v", page)
	}
	next := eng.mustTool("board.thread", map[string]any{"thread_id": id, "max_results": 1, "cursor": page["next_cursor"]})
	if next["posts"].([]any)[0].(map[string]any)["post_id"] != reply["post_id"] || next["next_cursor"] != "" {
		t.Fatalf("unexpected second page: %v", next)
	}
	for _, name := range []string{"board.get", "board.thread", "board.reply"} {
		var a map[string]any
		switch name {
		case "board.get":
			a = map[string]any{"post_id": id}
		case "board.thread":
			a = map[string]any{"thread_id": id}
		default:
			a = map[string]any{"thread_id": id, "request_id": uuid.NewString(), "body": "private access"}
		}
		if out, isErr := rep.tool(name, a); !isErr || (out["error"] != "not_found" && out["error"] != "forbidden") {
			t.Fatalf("%s exposed another project: %v", name, out)
		}
	}
	if hits := rep.mustTool("board.search", map[string]any{"query": "Karpenter telemetry"}); len(hits["posts"].([]any)) != 0 {
		t.Fatalf("search exposed another store: %v", hits)
	}
	if out, isErr := lead.tool("board.post", map[string]any{"store": "lead", "request_id": uuid.NewString(), "subject": "private", "body": "private"}); !isErr || out["error"] != "not_found" {
		t.Fatalf("personal store became board: %v", out)
	}
	if notes := eng.mustTool("memory.list", map[string]any{"store": "engineering"}); len(notes["records"].([]any)) != 0 {
		t.Fatalf("board disguised as notes: %v", notes)
	}
	if work := eng.mustTool("work.list", map[string]any{"store": "engineering"}); len(work["work"].([]any)) != 0 {
		t.Fatalf("board disguised as work: %v", work)
	}
	if d := eng.next(); d != nil {
		t.Fatalf("board message woke a seat: %+v", d)
	}
	if code, _ := e.request("POST", runtimeapi.PathToolCall+"board.post", "", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("anonymous write: %d", code)
	}

	// Revoking engineering membership invalidates read authority immediately.
	member := sp.Seats["engineer"]
	member.Teams = nil
	sp.Seats["engineer"] = member
	e.sync(sp)
	if out, isErr := eng.tool("board.get", map[string]any{"post_id": id}); !isErr || out["error"] != "forbidden" {
		t.Fatalf("revoked policy still allowed board read: %v", out)
	}
}
