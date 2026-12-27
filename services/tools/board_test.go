package tools

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/darcys22/steadmesh/pkg/compile"
	"github.com/darcys22/steadmesh/services/internal/orgfixture"
	"github.com/darcys22/steadmesh/services/metrics"
	"github.com/darcys22/steadmesh/services/store"
)

func TestBoardDescriptorsFollowSharedStoreGrants(t *testing.T) {
	r := New(Deps{Metrics: metrics.NewUnregistered()})
	m := orgfixture.Manifest(t)
	org := &store.Organization{Manifest: *m}
	for _, key := range []string{"lead", "rep_a", "rep_b"} {
		seat := &store.Seat{Key: key, Manifest: m.Seats[key]}
		names := map[string]bool{}
		for _, tool := range r.List(seat, org) {
			if strings.HasPrefix(tool.Name, "board.") {
				names[tool.Name] = true
			}
		}
		want := map[string]int{"lead": 7, "rep_a": 5, "rep_b": 0}
		if len(names) != want[key] {
			t.Fatalf("%s board tools: %v", key, names)
		}
		if key == "rep_a" && (names["board.post"] || names["board.reply"]) {
			t.Fatal("read-only seat offered board mutation")
		}
	}
}

func TestReplyRequiresReadWriteOnSameBoard(t *testing.T) {
	sm := compile.SeatManifest{
		PersonalMemory: "private",
		Capabilities: []compile.Capability{
			{Resource: "memory:private", Operations: []string{"read", "write"}},
			{Resource: "memory:project_a", Operations: []string{"read"}},
			{Resource: "memory:project_b", Operations: []string{"write"}},
		},
	}
	if boardAllowed("read", "write")(&sm, nil) {
		t.Fatal("combined read and write across stores")
	}
	sm.Capabilities = append(sm.Capabilities, compile.Capability{Resource: "memory:project_a", Operations: []string{"write"}})
	if got := boardKeys(&sm, "read", "write"); len(got) != 1 || got[0] != "project_a" {
		t.Fatalf("reply scopes = %v", got)
	}
}

func TestBoardPagesBoundedAndContinueAfterLastIncludedPost(t *testing.T) {
	posts := make([]store.BoardPost, 50)
	for i := range posts {
		posts[i] = store.BoardPost{ID: uuid.NewString(), ThreadID: uuid.NewString(), Subject: "topic",
			Body: strings.Repeat("é<", 1000), CreatedAt: time.Now().UTC().Add(time.Duration(i) * time.Second)}
	}
	for _, previews := range []bool{false, true} {
		out := boardPage(posts, 50, previews).(map[string]any)
		b, _ := json.Marshal(out)
		if len(b) > MaxResultBytes {
			t.Fatalf("oversized result: %d", len(b))
		}
		n := len(out["posts"].([]any))
		cursor, err := decodeBoardCursor(out["next_cursor"].(string))
		if err != nil || cursor == nil || n == 0 || n == len(posts) || cursor.ID != posts[n-1].ID || !cursor.CreatedAt.Equal(posts[n-1].CreatedAt) {
			t.Fatalf("bad continuation: returned %d, cursor %+v, %v", n, cursor, err)
		}
	}
	for _, invalid := range []string{"!", cursorAt(42), base64InvalidBoardCursor(t)} {
		if _, err := decodeBoardCursor(invalid); err == nil {
			t.Fatalf("accepted invalid cursor %s", invalid)
		}
	}
}

func base64InvalidBoardCursor(t *testing.T) string {
	t.Helper()
	return boardCursorAt(store.BoardPost{ID: fmt.Sprint(1), CreatedAt: time.Now()})
}
