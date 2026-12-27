package console

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/darcys22/steadmesh/pkg/runtimeapi"
)

const collaborationPageSize = 20

// loadOrgHeader avoids loading seat or pod state for pages that only depend
// on durable collaboration records.
func (s *server) loadOrgHeader(ctx context.Context, orgID, tab string) (*orgHeader, error) {
	org, err := s.Platform.Organization(ctx, orgID)
	if err != nil {
		return nil, err
	}
	crd, err := s.Cluster.Organization(ctx, orgID)
	if err != nil {
		return nil, err
	}
	return &orgHeader{Org: org, CRD: crd, Ready: operationalReady(crd), Tab: tab}, nil
}

func collaborationURL(orgID, page string) string {
	return "/orgs/" + url.PathEscape(orgID) + "/" + page
}

func nextPageURL(base, store, query, cursor string) string {
	if cursor == "" {
		return ""
	}
	return base + "?" + collaborationQuery(store, query, cursor, collaborationPageSize).Encode()
}

func (s *server) board(w http.ResponseWriter, r *http.Request) {
	ctx, orgID := r.Context(), r.PathValue("id")
	h, err := s.loadOrgHeader(ctx, orgID, "board")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	q := r.URL.Query()
	store, query, cursor := q.Get("store"), q.Get("query"), q.Get("cursor")
	p, err := s.Platform.Board(ctx, orgID, store, query, cursor, collaborationPageSize)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	base := collaborationURL(orgID, "board")
	s.render(w, r, "board", map[string]any{
		"H": h, "P": p, "Store": store, "Query": query, "Base": base,
		"NextURL": nextPageURL(base, store, query, p.NextCursor), "Now": s.Now(),
	})
}

func (s *server) boardThread(w http.ResponseWriter, r *http.Request) {
	ctx, orgID, thread := r.Context(), r.PathValue("id"), r.PathValue("thread")
	h, err := s.loadOrgHeader(ctx, orgID, "board")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p, err := s.Platform.BoardThread(ctx, orgID, thread, r.URL.Query().Get("cursor"), collaborationPageSize)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if p.Thread == nil {
		s.fail(w, r, ErrNotFound)
		return
	}
	base := collaborationURL(orgID, "board")
	s.render(w, r, "board_thread", map[string]any{
		"H": h, "P": p, "Base": base, "Now": s.Now(),
		"NextURL": nextPageURL(base+"/"+url.PathEscape(thread), "", "", p.NextCursor),
	})
}

func (s *server) memory(w http.ResponseWriter, r *http.Request) {
	ctx, orgID := r.Context(), r.PathValue("id")
	h, err := s.loadOrgHeader(ctx, orgID, "memory")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	q := r.URL.Query()
	store, query, cursor := q.Get("store"), q.Get("query"), q.Get("cursor")
	p, err := s.Platform.Memory(ctx, orgID, store, query, cursor, collaborationPageSize)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	base := collaborationURL(orgID, "memory")
	s.render(w, r, "memory", map[string]any{
		"H": h, "P": p, "Store": store, "Query": query, "Base": base,
		"NextURL": nextPageURL(base, store, query, p.NextCursor), "Now": s.Now(),
	})
}

func (s *server) memoryRecord(w http.ResponseWriter, r *http.Request) {
	ctx, orgID, record := r.Context(), r.PathValue("id"), r.PathValue("record")
	revision := 0
	if value := r.URL.Query().Get("revision"); value != "" {
		num, err := strconv.ParseInt(value, 10, 32)
		if err != nil || num < 1 {
			http.Error(w, "revision must be a positive integer", http.StatusBadRequest)
			return
		}
		revision = int(num)
	}
	h, err := s.loadOrgHeader(ctx, orgID, "memory")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p, err := s.Platform.MemoryRecord(ctx, orgID, record, revision)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	base := collaborationURL(orgID, "memory")
	s.render(w, r, "memory_record", map[string]any{
		"H": h, "R": p, "Base": base, "RecordURL": base + "/" + url.PathEscape(record),
		"Historical": revision > 0, "Now": s.Now(),
	})
}

func (s *server) conversations(w http.ResponseWriter, r *http.Request) {
	ctx, orgID := r.Context(), r.PathValue("id")
	h, err := s.loadOrgHeader(ctx, orgID, "conversations")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	convs, err := s.Platform.Conversations(ctx, orgID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	q := r.URL.Query()
	kind, binding, participant := q.Get("kind"), q.Get("binding"), q.Get("participant")
	var kinds []string
	var visible []runtimeapi.ConsoleConversation
	for _, c := range convs {
		if !slices.Contains(kinds, c.Kind) {
			kinds = append(kinds, c.Kind)
		}
		if (kind == "" || c.Kind == kind) &&
			(binding == "" || strings.Contains(strings.ToLower(c.Binding), strings.ToLower(binding))) &&
			(participant == "" || slices.ContainsFunc(c.Participants, func(p string) bool {
				return strings.Contains(strings.ToLower(p), strings.ToLower(participant))
			})) {
			visible = append(visible, c)
		}
	}
	slices.Sort(kinds)
	s.render(w, r, "conversations", map[string]any{
		"H": h, "Conversations": visible, "Kinds": kinds, "Kind": kind,
		"Binding": binding, "Participant": participant, "Now": s.Now(),
	})
}
