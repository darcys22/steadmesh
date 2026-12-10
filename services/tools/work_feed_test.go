package tools

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestRankWorkFeedPersonalizesAndRespectsRevisions(t *testing.T) {
	now := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	candidates := []workFeedCandidate{
		{&workItem{ID: "board/W-1", Owner: "alice", Status: WorkInProgress, Objective: "Review inference latency", DependsOn: []string{"board/W-3"}}, 2, now},
		{&workItem{ID: "board/W-2", Owner: "bob", Status: WorkInProgress, Objective: "Review billing receipts"}, 1, now},
		{&workItem{ID: "board/W-3", Status: WorkDone, Objective: "Dependency just completed"}, 3, now.Add(-time.Hour)},
		{&workItem{ID: "board/W-4", Status: WorkReady, Objective: "Compare benchmarks", Log: []workLog{{Text: "Inference latency measurements"}}}, 1, now},
		{&workItem{ID: "board/W-5", Status: WorkReady, Objective: "Billing reconciliation"}, 1, now},
	}
	alice := rankWorkFeed(candidates, "alice", "", map[string]int{"board/W-1": 2, "board/W-3": 2}, 2)
	if len(alice) != 2 || alice[0].WorkID != "board/W-3" || alice[0].Revision != 3 || alice[1].WorkID != "board/W-4" || alice[1].LatestNote == "" {
		t.Fatalf("unexpected Alice feed: %+v", alice)
	}
	bob := rankWorkFeed(candidates, "bob", "", nil, 2)
	if len(bob) != 2 || bob[0].WorkID != "board/W-2" || bob[1].WorkID != "board/W-5" {
		t.Fatalf("unexpected Bob feed: %+v", bob)
	}
	guest := rankWorkFeed(candidates, "guest", "inference", nil, 2)
	if len(guest) != 2 || guest[0].WorkID != "board/W-1" || guest[1].WorkID != "board/W-4" {
		t.Fatalf("unexpected focus or tie order: %+v", guest)
	}
}

func TestRankWorkFeedBoundsExcerpts(t *testing.T) {
	long := strings.Repeat("測", 500)
	items := rankWorkFeed([]workFeedCandidate{{item: &workItem{ID: "board/W-1", Objective: long, Log: []workLog{{Text: long}}}, revision: 1}}, "alice", "", nil, 1)
	if len(items) != 1 || len(items[0].Objective) > 240 || len(items[0].LatestNote) > 240 || !utf8.ValidString(items[0].Objective) || !utf8.ValidString(items[0].LatestNote) {
		t.Fatalf("unbounded or malformed excerpt: %+v", items)
	}
}
