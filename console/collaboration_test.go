package console

import (
	"context"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/darcys22/steadmesh/pkg/runtimeapi"
)

const (
	boardThreadID = "77777777-7777-7777-7777-777777777777"
	boardReplyID  = "88888888-8888-8888-8888-888888888888"
	memoryID      = "99999999-9999-9999-9999-999999999999"
	nextCursor    = "opaque +&=?/"
)

func testRootPost() runtimeapi.ConsoleBoardPost {
	return runtimeapi.ConsoleBoardPost{
		ID: boardThreadID, ThreadID: boardThreadID, Store: "engineering", Author: "lead",
		Subject: "Release notes", Body: "<script>alert(1)</script>\nBuild passed.", CreatedAt: now,
	}
}

func (f *fakePlatform) Board(_ context.Context, id, store, query, cursor string, limit int) (*runtimeapi.ConsoleBoardPage, error) {
	if id != orgID {
		return nil, ErrNotFound
	}
	f.boardArgs = []string{store, query, cursor, strconv.Itoa(limit)}
	post := testRootPost()
	if query != "" {
		post.ID = boardReplyID
		post.Subject = "Matching reply"
	}
	return &runtimeapi.ConsoleBoardPage{
		Stores: []string{"engineering", "research"}, Posts: []runtimeapi.ConsoleBoardPost{post},
		NextCursor: nextCursor,
	}, nil
}

func (f *fakePlatform) BoardThread(_ context.Context, id, thread, cursor string, limit int) (*runtimeapi.ConsoleBoardPage, error) {
	if id != orgID || thread != boardThreadID {
		return nil, ErrNotFound
	}
	f.boardArgs = []string{thread, cursor, strconv.Itoa(limit)}
	root := testRootPost()
	return &runtimeapi.ConsoleBoardPage{
		Thread: &root, Posts: []runtimeapi.ConsoleBoardPost{{ID: boardReplyID, ThreadID: boardThreadID,
			Store: "engineering", Author: "rep_a", Body: "Follow-up <img src=x onerror=alert(1)>", CreatedAt: now}},
		NextCursor: nextCursor,
	}, nil
}

func (f *fakePlatform) Memory(_ context.Context, id, store, query, cursor string, limit int) (*runtimeapi.ConsoleMemoryPage, error) {
	if id != orgID {
		return nil, ErrNotFound
	}
	f.memoryArgs = []string{store, query, cursor, strconv.Itoa(limit)}
	return &runtimeapi.ConsoleMemoryPage{
		Stores: []string{"engineering", "research"},
		Records: []runtimeapi.ConsoleMemoryRecord{{RecordID: memoryID, Store: "research", Path: "notes/architecture.md",
			Author: "lead", Revision: 2, Snippet: "<b>Persistent note</b>", UpdatedAt: now}},
		NextCursor: nextCursor,
	}, nil
}

func (f *fakePlatform) MemoryRecord(_ context.Context, id, record string, revision int) (*runtimeapi.ConsoleMemoryRecord, error) {
	if id != orgID || record != memoryID {
		return nil, ErrNotFound
	}
	f.memoryArgs = []string{record, strconv.Itoa(revision)}
	if revision == 0 {
		revision = 2
	}
	return &runtimeapi.ConsoleMemoryRecord{
		RecordID: memoryID, Store: "research", Path: "notes/architecture.md", Revision: revision,
		Author: "lead", Text: "A stored note\n<script>alert(1)</script>", UpdatedAt: now,
		History: []runtimeapi.ConsoleMemoryRevision{
			{Revision: 2, Author: "lead", CreatedAt: now}, {Revision: 1, Author: "rep_a", CreatedAt: now},
		},
	}, nil
}

func collaborationHandler(t *testing.T, p *fakePlatform) http.Handler {
	t.Helper()
	h, err := New(Config{Platform: p, Cluster: fakeCluster{}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func viewPath(t *testing.T, h http.Handler, path string, wantStatus int, want ...string) string {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	if w.Code != wantStatus {
		t.Fatalf("%s: status %d, want %d: %s", path, w.Code, wantStatus, w.Body)
	}
	if wantStatus == http.StatusOK && w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("%s: collaboration pages must not be cached", path)
	}
	body := w.Body.String()
	for _, text := range want {
		if !strings.Contains(body, text) {
			t.Errorf("%s: missing %q", path, text)
		}
	}
	return body
}

func nextURL(t *testing.T, body string) *url.URL {
	t.Helper()
	m := regexp.MustCompile(`href="([^"]+)" rel="next"`).FindStringSubmatch(body)
	if m == nil {
		t.Fatal("next page link missing")
	}
	u, err := url.Parse(html.UnescapeString(m[1]))
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestCollaborationBoardPages(t *testing.T) {
	p := &fakePlatform{}
	h := collaborationHandler(t, p)
	base := "/orgs/" + orgID + "/board"
	body := viewPath(t, h, base, http.StatusOK, "Message board", "Recent threads", "Release notes", base+"/"+boardThreadID,
		"Build passed.", "&lt;script&gt;alert(1)&lt;/script&gt;")
	if strings.Contains(body, "<script>alert(1)</script>") {
		t.Fatal("stored board content rendered as HTML")
	}
	query := "a&b <x>"
	body = viewPath(t, h, base+"?store=engineering&query="+url.QueryEscape(query), http.StatusOK, "Search results", "Matching reply",
		"reply", base+"/"+boardThreadID)
	if strings.Contains(body, base+"/"+boardReplyID) {
		t.Fatal("search hit reply linked to reply instead of thread")
	}
	if got := strings.Join(p.boardArgs, "|"); got != "engineering|"+query+"||20" {
		t.Fatalf("search args = %s", got)
	}
	u := nextURL(t, body)
	if u.Path != base || u.Query().Get("store") != "engineering" || u.Query().Get("query") != query || u.Query().Get("cursor") != nextCursor {
		t.Fatalf("next URL lost search state: %s", u)
	}
	viewPath(t, h, u.String(), http.StatusOK, "Search results")
	if p.boardArgs[2] != nextCursor {
		t.Fatal("opaque board cursor not forwarded")
	}
	body = viewPath(t, h, base+"/"+boardThreadID, http.StatusOK, "Release notes", "Replies", "Follow-up &lt;img",
		"Build passed.", "rep_a")
	if strings.Contains(body, "<img src=x") {
		t.Fatal("reply HTML not escaped")
	}
	if u := nextURL(t, body); u.Path != base+"/"+boardThreadID || u.Query().Get("cursor") != nextCursor {
		t.Fatalf("thread pagination incorrect: %s", u)
	}
	viewPath(t, h, base+"/unknown", http.StatusNotFound, "not found")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, base, strings.NewReader("unauthorised write")))
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("board accepted a mutation route: %d", w.Code)
	}
}

func TestCollaborationMemoryPages(t *testing.T) {
	p := &fakePlatform{}
	h := collaborationHandler(t, p)
	base := "/orgs/" + orgID + "/memory"
	body := viewPath(t, h, base+"?store=research&query=persistent", http.StatusOK, "Project memory", "Search results", "notes/architecture.md",
		"revision 2", "&lt;b&gt;Persistent note&lt;/b&gt;", base+"/"+memoryID)
	u := nextURL(t, body)
	if u.Path != base || u.Query().Get("store") != "research" || u.Query().Get("query") != "persistent" || u.Query().Get("cursor") != nextCursor {
		t.Fatalf("memory next URL lost search state: %s", u)
	}
	viewPath(t, h, u.String(), http.StatusOK, "Search results")
	if p.memoryArgs[2] != nextCursor {
		t.Fatal("opaque memory cursor not forwarded")
	}
	body = viewPath(t, h, base+"/"+memoryID, http.StatusOK, "notes/architecture.md", "Revision history", "A stored note",
		"&lt;script&gt;alert(1)&lt;/script&gt;", "?revision=1", "?revision=2")
	if strings.Contains(body, "<script>alert(1)</script>") {
		t.Fatal("stored memory rendered unescaped")
	}
	if p.memoryArgs[1] != "0" {
		t.Fatal("default memory detail did not request live revision")
	}
	viewPath(t, h, base+"/"+memoryID+"?revision=1", http.StatusOK, "historical revision", "View current revision")
	if p.memoryArgs[1] != "1" {
		t.Fatal("memory revision not forwarded")
	}
	viewPath(t, h, base+"/"+memoryID+"?revision=-1", http.StatusBadRequest, "revision")
	viewPath(t, h, base+"/unknown", http.StatusNotFound, "not found")
}

func TestTasksAndConversationsNavigation(t *testing.T) {
	p := &fakePlatform{conversations: []runtimeapi.ConsoleConversation{
		{ID: convID, Kind: "internal", Participants: []string{"lead", "rep_a"}, Messages: 3, LastAt: now},
		{ID: "human", Kind: "human", Binding: "operator-alice", Participants: []string{"rep_b"}, Messages: 1, LastAt: now},
	}}
	h := collaborationHandler(t, p)
	base := "/orgs/" + orgID
	viewPath(t, h, base+"/tasks", http.StatusOK, "Task tracker", "engineering/W-3", "waiting for the OAuth client id",
		base+"/board", base+"/memory", base+"/conversations")
	viewPath(t, h, base+"/work", http.StatusOK, "engineering/W-3")
	body := viewPath(t, h, base+"/conversations", http.StatusOK, "Recent conversations", "operator-alice", "rep_a",
		"/conversations/"+convID+"?org="+orgID)
	if !strings.Contains(body, base+"/conversations\" aria-current=\"page\"") {
		t.Fatal("conversations tab not marked current")
	}
	body = viewPath(t, h, base+"/conversations?kind=internal&participant=lead", http.StatusOK, "rep_a")
	if strings.Contains(body, "operator-alice") {
		t.Fatal("conversation filters did not hide the unrelated binding")
	}
	viewPath(t, h, "/conversations/"+convID+"?org="+orgID, http.StatusOK, "please build the login page", base+"/conversations")
	viewPath(t, h, base+"/activity", http.StatusOK, "Communication map", base+"/conversations")
}

type collaborationTransport func(*http.Request) (*http.Response, error)

func (f collaborationTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestCollaborationPlatformClient(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte("operator-token\n"), 0600); err != nil {
		t.Fatal(err)
	}
	client := NewPlatformClient("https://test.invalid", path)
	var request *http.Request
	client.HTTP = &http.Client{Transport: collaborationTransport(func(r *http.Request) (*http.Response, error) {
		request = r
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})}
	ctx := context.Background()
	assert := func(path string, query map[string]string) {
		t.Helper()
		if request == nil || request.Method != http.MethodGet || request.URL.Path != path ||
			request.Header.Get("Authorization") != "Bearer operator-token" {
			t.Fatalf("unexpected request: %v", request)
		}
		for key, value := range query {
			if request.URL.Query().Get(key) != value {
				t.Errorf("query %s: %q, want %q", key, request.URL.Query().Get(key), value)
			}
		}
	}
	base := runtimeapi.PathConsoleOrgs + "/" + orgID
	if _, err := client.Board(ctx, orgID, "research", "a&b", nextCursor, 20); err != nil {
		t.Fatal(err)
	}
	assert(base+"/board", map[string]string{"store": "research", "query": "a&b", "cursor": nextCursor, "limit": "20"})
	if _, err := client.BoardThread(ctx, orgID, boardThreadID, nextCursor, 20); err != nil {
		t.Fatal(err)
	}
	assert(base+"/board/"+boardThreadID, map[string]string{"cursor": nextCursor, "limit": "20"})
	if _, err := client.Memory(ctx, orgID, "research", "test", nextCursor, 20); err != nil {
		t.Fatal(err)
	}
	assert(base+"/memory", map[string]string{"store": "research", "query": "test", "cursor": nextCursor, "limit": "20"})
	if _, err := client.MemoryRecord(ctx, orgID, memoryID, 1); err != nil {
		t.Fatal(err)
	}
	assert(base+"/memory/"+memoryID, map[string]string{"revision": "1"})
}
