//go:build integration

package store

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/darcys22/steadmesh/pkg/spec"
	"github.com/darcys22/steadmesh/services/internal/orgfixture"
)

func TestBoardStorageFenceRetirementAndPurge(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	res := syncOrg(t, s, orgfixture.Manifest(t))
	org, author := res.OrganizationID, res.Seats["lead"].SeatID
	f := lease(t, s, author)
	ids := storeIDs(t, s, org, "engineering")
	in := BoardWrite{OrganizationID: org, StoreIDs: ids, RequestID: uuid.NewString(), Subject: "Decisions", Body: "Preserve durable threads"}
	post, err := s.AppendBoardPost(ctx, f, in)
	if err != nil {
		t.Fatal(err)
	}
	replyID := uuid.NewString()
	reply, err := s.AppendBoardPost(ctx, f, BoardWrite{OrganizationID: org, StoreIDs: ids, ThreadID: post.ID, RequestID: replyID, Body: "Checkpoint applied"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.BoardPost(ctx, org, post.ID, storeIDs(t, s, org, "organisation")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-store read: %v", err)
	}
	if _, err := s.BoardPost(ctx, uuid.NewString(), post.ID, ids); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-org read: %v", err)
	}
	in.StoreIDs = storeIDs(t, s, org, "lead")
	in.RequestID = uuid.NewString()
	if _, err := s.AppendBoardPost(ctx, f, in); !errors.Is(err, ErrNotFound) {
		t.Fatalf("personal store accepted board post: %v", err)
	}
	_ = lease(t, s, author)
	in.StoreIDs = ids
	if _, err := s.AppendBoardPost(ctx, f, in); !errors.Is(err, ErrFenced) {
		t.Fatalf("stale generation allowed write: %v", err)
	}

	// A retired store retains its rows, but a newly declared store with the
	// same key has a new identity and cannot access the retained board.
	sp := orgfixture.Spec()
	team := sp.Teams["engineering"]
	team.SharedMemory = nil
	sp.Teams["engineering"] = team
	delete(sp.MemoryStores, "engineering")
	syncOrg(t, s, orgfixture.Compile(t, sp))
	if _, err := s.BoardPost(ctx, org, post.ID, ids); !errors.Is(err, ErrNotFound) {
		t.Fatalf("retired store board readable: %v", err)
	}
	sp.MemoryStores["engineering"] = spec.MemoryStore{}
	team.SharedMemory = map[string][]string{"engineering": {"read", "search", "write"}}
	sp.Teams["engineering"] = team
	syncOrg(t, s, orgfixture.Compile(t, sp))
	fresh := storeIDs(t, s, org, "engineering")
	if fresh[0] == ids[0] {
		t.Fatal("retired store reused")
	}
	for _, id := range []string{post.ID, reply.ID} {
		if _, err := s.BoardPost(ctx, org, id, fresh); !errors.Is(err, ErrNotFound) {
			t.Fatalf("redeclared store inherits board posts: %v", err)
		}
	}
	if err := s.DeleteOrganization(ctx, org, true); err != nil {
		t.Fatalf("organisation purge blocked by posts: %v", err)
	}
	var count int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM board_posts WHERE organization_id = $1`, org).Scan(&count); err != nil || count != 0 {
		t.Fatalf("purge left board posts: %d, %v", count, err)
	}
}

func TestBoardRetirementHonorsDeleteRetention(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	sp := orgfixture.Spec()
	sp.MemoryStores["engineering"] = spec.MemoryStore{Retention: "delete"}
	res := syncOrg(t, s, orgfixture.Compile(t, sp))
	org, author := res.OrganizationID, res.Seats["lead"].SeatID
	ids := storeIDs(t, s, org, "engineering")
	post, err := s.AppendBoardPost(ctx, lease(t, s, author), BoardWrite{OrganizationID: org, StoreIDs: ids,
		RequestID: uuid.NewString(), Subject: "Temporary", Body: "Delete this board when retired"})
	if err != nil {
		t.Fatal(err)
	}
	team := sp.Teams["engineering"]
	team.SharedMemory = nil
	sp.Teams["engineering"] = team
	delete(sp.MemoryStores, "engineering")
	syncOrg(t, s, orgfixture.Compile(t, sp))
	var count int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM board_posts WHERE id = $1`, post.ID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("retired delete store retained board post: %d %v", count, err)
	}
}

func TestBoardSurvivesAuthorRetirementAndConcurrentRetry(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	sp := orgfixture.Spec()
	res := syncOrg(t, s, orgfixture.Compile(t, sp))
	org, author := res.OrganizationID, res.Seats["lead"].SeatID
	ids := storeIDs(t, s, org, "engineering")
	f := lease(t, s, author)
	in := BoardWrite{OrganizationID: org, StoreIDs: ids, RequestID: uuid.NewString(), Subject: "Finding", Body: "Retain even after the agent retires"}
	type outcome struct {
		post *BoardPost
		err  error
	}
	results := make(chan outcome, 4)
	var wg sync.WaitGroup
	for range cap(results) {
		wg.Go(func() {
			post, err := s.AppendBoardPost(ctx, f, in)
			results <- outcome{post, err}
		})
	}
	wg.Wait()
	close(results)
	id := ""
	for r := range results {
		if r.err != nil {
			t.Fatal(r.err)
		}
		if id == "" {
			id = r.post.ID
		} else if id != r.post.ID {
			t.Fatalf("concurrent request produced %s and %s", id, r.post.ID)
		}
	}
	posts, err := s.BoardPosts(ctx, BoardQuery{OrganizationID: org, StoreIDs: ids, Limit: 10})
	if err != nil || len(posts) != 1 {
		t.Fatalf("duplicate thread after retry: %d %v", len(posts), err)
	}
	delete(sp.Seats, "lead")
	delete(sp.Grants, "lead_tracker")
	delete(sp.Grants, "org_memory_lead")
	delete(sp.MessageRoutes, "rep_a_to_lead")
	delete(sp.MessageRoutes, "rep_b_to_lead")
	delete(sp.MessageRoutes, "lead_engineer")
	syncOrg(t, s, orgfixture.Compile(t, sp))
	if _, err := s.FinishRetirement(ctx, author, nil); err != nil {
		t.Fatal(err)
	}
	// A new connection (like a restarted board service) can read the
	// existing thread. It retains the original author identity.
	reopened, err := Open(ctx, s.pool.Config().ConnString())
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	got, err := reopened.BoardPost(ctx, org, id, ids)
	if err != nil || got.AuthorID != author || got.Body != in.Body {
		t.Fatalf("retired author post: %+v %v", got, err)
	}
	in.RequestID = uuid.NewString()
	if _, err := reopened.AppendBoardPost(ctx, f, in); err == nil {
		t.Fatal("retired author could still post")
	}
}
