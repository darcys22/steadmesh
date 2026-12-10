package api

import (
	"context"
	"encoding/hex"
	"net/http"
	"strings"

	"github.com/darcys22/steadmesh/services/auth"
)

// Review routes accept a separately authenticated human principal. A seat,
// worker, console or controller token cannot confer review authority.
func (s *server) registerConnectorApprovals(mux *http.ServeMux) {
	const prefix = "/v1/connector-approvals"
	mux.HandleFunc("GET "+prefix, s.reviewConnectorApproval)
	mux.HandleFunc("GET "+prefix+"/{id}", s.reviewConnectorApproval)
	mux.HandleFunc("POST "+prefix+"/{id}/{decision}/{hash}", s.reviewConnectorApproval)
}

func (s *server) reviewConnectorApproval(w http.ResponseWriter, r *http.Request) {
	verifier, ok := s.Auth.(interface {
		Reviewer(context.Context, string) (string, error)
	})
	if !ok {
		authError(w, auth.ErrForbidden)
		return
	}
	user, err := verifier.Reviewer(r.Context(), bearer(r))
	if err != nil {
		authError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	id := r.PathValue("id")
	if r.Method == http.MethodGet {
		a, err := s.Store.ConnectorApprovals(r.Context(), user, id)
		if err != nil {
			s.storeError(w, r, err)
			return
		}
		if id != "" {
			writeJSON(w, http.StatusOK, a[0])
			return
		}
		writeJSON(w, http.StatusOK, a)
		return
	}
	hash := r.PathValue("hash")
	b, err := hex.DecodeString(hash)
	if err != nil || len(b) != 32 || strings.ToLower(hash) != hash {
		writeError(w, http.StatusBadRequest, "invalid", "invalid binding hash")
		return
	}
	if err := s.Store.DecideConnectorApproval(r.Context(), user, id, hash, r.PathValue("decision")); err != nil {
		s.storeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
