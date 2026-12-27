package api

import (
	"net/http"
	"strconv"

	"github.com/darcys22/steadmesh/services/store"
)

func (s *server) consoleProjectFilter(w http.ResponseWriter, r *http.Request) (store.ConsoleProjectFilter, bool) {
	w.Header().Set("Cache-Control", "no-store")
	q := r.URL.Query()
	out := store.ConsoleProjectFilter{Store: q.Get("store"), Query: q.Get("query"), Cursor: q.Get("cursor"),
		Limit: 20, Compartments: s.ConsoleProjectCompartments}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			writeError(w, http.StatusBadRequest, "invalid", "limit must be a positive integer")
			return out, false
		}
		out.Limit = min(n, 50)
	}
	return out, true
}

func (s *server) consoleBoard(w http.ResponseWriter, r *http.Request) {
	filter, ok := s.consoleProjectFilter(w, r)
	if !ok {
		return
	}
	out, err := s.Store.ConsoleProjectBoard(r.Context(), r.PathValue("id"), filter)
	if err != nil {
		s.storeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) consoleBoardThread(w http.ResponseWriter, r *http.Request) {
	filter, ok := s.consoleProjectFilter(w, r)
	if !ok {
		return
	}
	out, err := s.Store.ConsoleProjectBoardThread(r.Context(), r.PathValue("id"), r.PathValue("thread"), filter)
	if err != nil {
		s.storeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) consoleProjectMemory(w http.ResponseWriter, r *http.Request) {
	filter, ok := s.consoleProjectFilter(w, r)
	if !ok {
		return
	}
	out, err := s.Store.ConsoleProjectMemory(r.Context(), r.PathValue("id"), filter)
	if err != nil {
		s.storeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) consoleProjectMemoryRecord(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	revision := 0
	if v := r.URL.Query().Get("revision"); v != "" {
		n, err := strconv.ParseInt(v, 10, 32)
		if err != nil || n <= 0 {
			writeError(w, http.StatusBadRequest, "invalid", "revision must be a positive integer")
			return
		}
		revision = int(n)
	}
	out, err := s.Store.ConsoleProjectMemoryRecord(r.Context(), r.PathValue("id"), r.PathValue("record"), revision, s.ConsoleProjectCompartments)
	if err != nil {
		s.storeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
