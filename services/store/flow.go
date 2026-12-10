package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// Called under the organization lock. Remember even the default compartment:
// removal, adoption, or disabling the map cannot reclassify retained data.
func pinFlowCompartments(ctx context.Context, tx pgx.Tx, orgID string, resources map[string]string) error {
	raw, err := json.Marshal(resources)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO resource_flow_compartments(organization_id, resource, compartment)
		SELECT $1, key, value FROM jsonb_each_text($2::jsonb) ORDER BY key
		ON CONFLICT (organization_id, resource) DO NOTHING`, orgID, raw)
	if err != nil {
		return err
	}
	var conflict string
	err = tx.QueryRow(ctx, `SELECT p.key FROM jsonb_each_text($2::jsonb) p
		JOIN resource_flow_compartments f ON f.organization_id=$1 AND f.resource=p.key
		WHERE p.value <> f.compartment ORDER BY p.key LIMIT 1`, orgID, raw).Scan(&conflict)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return fmt.Errorf("%w: flow_compartments.%s: existing resource compartment is immutable", ErrInvalid, conflict)
}
