package tools

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"
	"unicode"
)

const (
	workFeedWindow = 100
	workFeedLimit  = 10
)

type workFeedEntry struct {
	WorkID     string    `json:"work_id"`
	Revision   int       `json:"revision"`
	Objective  string    `json:"objective"`
	Status     string    `json:"status"`
	Owner      string    `json:"owner,omitempty"`
	UpdatedAt  time.Time `json:"updated_at"`
	LatestNote string    `json:"latest_note,omitempty"`
	Reason     string    `json:"reason"`
}

type seenWorkRevision struct {
	WorkID   string `json:"work_id"`
	Revision int    `json:"revision"`
}

type workFeedCandidate struct {
	item     *workItem
	revision int
	updated  time.Time
}

func (r *Registry) workForYou(ctx context.Context, c *Call) (any, error) {
	var a struct {
		Store      string             `json:"store"`
		Focus      string             `json:"focus"`
		Seen       []seenWorkRevision `json:"seen"`
		MaxResults int                `json:"max_results"`
	}
	if err := decode(c, &a); err != nil {
		return nil, err
	}
	if a.Store == "" || a.Store == c.Seat.Manifest.PersonalMemory {
		return nil, toolErr("invalid", "a shared work store is required")
	}
	if len(a.Focus) > 1024 || len(a.Seen) > workFeedWindow || a.MaxResults < 0 || a.MaxResults > workFeedLimit {
		return nil, toolErr("invalid", "focus, seen revisions or max_results exceed feed bounds")
	}
	seen := make(map[string]int, len(a.Seen))
	for _, entry := range a.Seen {
		if entry.Revision < 1 || !workIDRe.MatchString(entry.WorkID) || !strings.HasPrefix(entry.WorkID, a.Store+"/") {
			return nil, toolErr("invalid", "seen must contain this board’s work IDs and positive revisions")
		}
		seen[entry.WorkID] = max(seen[entry.WorkID], entry.Revision)
	}
	if err := checkTeamWork(c, a.Store); err != nil {
		return nil, err
	}
	ids, err := r.authorisedStores(ctx, c, "read", a.Store)
	if err != nil {
		return nil, err
	}
	recs, err := r.d.Store.RecentWorkFeedRecords(ctx, c.Seat.OrganizationID, ids, workFeedWindow+1)
	if err != nil {
		return nil, err
	}
	truncated := len(recs) > workFeedWindow
	candidates := make([]workFeedCandidate, 0, min(len(recs), workFeedWindow))
	for _, rec := range recs[:min(len(recs), workFeedWindow)] {
		w, err := decodeWork(&rec)
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, workFeedCandidate{w, rec.Revision, rec.UpdatedAt})
	}
	limit := a.MaxResults
	if limit == 0 {
		limit = 5
	}
	entries := rankWorkFeed(candidates, c.Seat.Key, a.Focus, seen, limit)
	return fit(entries, 0, false, func(items []workFeedEntry, next string) any {
		return map[string]any{"work": items, "window_truncated": truncated, "response_truncated": next != ""}
	}), nil
}

func rankWorkFeed(candidates []workFeedCandidate, seat, focus string, seen map[string]int, limit int) []workFeedEntry {
	terms := feedTerms(nil, focus)
	linked := make(map[string]bool)
	owned := make(map[string]bool)
	for _, row := range candidates {
		w := row.item
		if w.Owner != seat || w.Status == WorkDone || w.Status == WorkCancelled {
			continue
		}
		owned[w.ID] = true
		terms = feedTerms(terms, w.Objective)
		for _, id := range w.DependsOn {
			linked[id] = true
		}
		if w.Parent != "" {
			linked[w.Parent] = true
		}
	}
	type ranked struct {
		row    workFeedCandidate
		score  int
		reason string
	}
	var rankedRows []ranked
	for _, row := range candidates {
		w := row.item
		if row.revision <= seen[w.ID] {
			continue
		}
		score, reason := 0, "recent board activity"
		switch {
		case w.Owner == seat:
			score, reason = 300, "assigned to you"
		case linked[w.ID] || owned[w.Parent] || slices.ContainsFunc(w.DependsOn, func(id string) bool { return owned[id] }):
			score, reason = 200, "linked to your active work"
		default:
			candidateTerms := feedTerms(nil, w.Objective)
			if len(w.Log) > 0 {
				candidateTerms = feedTerms(candidateTerms, w.Log[len(w.Log)-1].Text)
			}
			matches := 0
			for term := range candidateTerms {
				if terms[term] {
					matches++
				}
			}
			if matches > 0 {
				score, reason = 100+min(matches, 20), "matches your focus or active work"
			}
		}
		rankedRows = append(rankedRows, ranked{row, score, reason})
	}
	slices.SortFunc(rankedRows, func(a, b ranked) int {
		if n := cmp.Compare(b.score, a.score); n != 0 {
			return n
		}
		if n := b.row.updated.Compare(a.row.updated); n != 0 {
			return n
		}
		return cmp.Compare(a.row.item.ID, b.row.item.ID)
	})
	entries := make([]workFeedEntry, 0, min(limit, len(rankedRows)))
	for _, pick := range rankedRows[:min(limit, len(rankedRows))] {
		row, w := pick.row, pick.row.item
		objective, _ := truncate(w.Objective, 240)
		note := ""
		if len(w.Log) > 0 {
			note, _ = truncate(w.Log[len(w.Log)-1].Text, 240)
		}
		entries = append(entries, workFeedEntry{w.ID, row.revision, objective, w.Status, w.Owner, row.updated, note, pick.reason})
	}
	return entries
}

func feedTerms(terms map[string]bool, value string) map[string]bool {
	if terms == nil {
		terms = make(map[string]bool)
	}
	for _, term := range strings.FieldsFunc(strings.ToLower(value), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if len(terms) >= 128 {
			break
		}
		if len(term) < 3 || len(term) > 64 {
			continue
		}
		switch term {
		case "the", "and", "for", "with", "from", "this", "that", "into", "work", "update", "implement", "add", "fix", "review", "improve", "check", "build", "test":
			continue
		}
		terms[term] = true
	}
	return terms
}
