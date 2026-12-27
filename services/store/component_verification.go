package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/darcys22/steadmesh/pkg/runtimeapi"
)

func (s *Store) RecordComponentVerification(ctx context.Context, orgID, adapter, manifestDigest string, report runtimeapi.VerifyResponse) error {
	raw, err := json.Marshal(report)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `INSERT INTO component_verifications (organization_id, adapter, manifest_digest, report)
		SELECT id, $2, $3, $4 FROM organizations
		WHERE id = $1 AND deleted_at IS NULL AND active_revision = $3
		ON CONFLICT (organization_id, adapter) DO UPDATE SET manifest_digest = EXCLUDED.manifest_digest,
			report = EXCLUDED.report, checked_at = now()`, orgID, adapter, manifestDigest, raw)
	return err
}

func (s *Store) ComponentVerification(ctx context.Context, orgID, adapter, manifestDigest string, maxAge time.Duration) (runtimeapi.VerifyResponse, error) {
	var report runtimeapi.VerifyResponse
	var raw []byte
	err := s.pool.QueryRow(ctx, `SELECT v.report FROM component_verifications v JOIN organizations o ON o.id = v.organization_id
		WHERE v.organization_id = $1 AND v.adapter = $2 AND v.manifest_digest = $3
			AND o.active_revision = $3 AND o.deleted_at IS NULL
			AND v.checked_at >= now() - make_interval(secs => $4)`, orgID, adapter, manifestDigest, maxAge.Seconds()).Scan(&raw)
	if err != nil {
		return report, notFound(err)
	}
	err = json.Unmarshal(raw, &report)
	return report, err
}
