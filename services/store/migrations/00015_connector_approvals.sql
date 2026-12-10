-- +goose Up
ALTER TABLE organizations ADD COLUMN approval_epoch bigint NOT NULL DEFAULT 1;
CREATE TABLE connector_approvals (
    id uuid PRIMARY KEY,
    binding_hash text NOT NULL,
    organization_id uuid NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    seat_id uuid NOT NULL REFERENCES seats(id) ON DELETE CASCADE,
    execution_id uuid NOT NULL REFERENCES executions(id) ON DELETE CASCADE,
    worker_id uuid,
    generation bigint NOT NULL,
    policy_revision bigint NOT NULL,
    approval_epoch bigint NOT NULL,
    connection text NOT NULL,
    operation text NOT NULL,
    target text NOT NULL,
    arguments bytea,
    state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','approved','denied','consumed')),
    decided_by text,
    decided_at timestamptz,
    operation_id uuid REFERENCES connector_operations(id),
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL DEFAULT (now() + interval '15 minutes')
);
CREATE INDEX connector_approvals_binding ON connector_approvals (binding_hash, created_at DESC);
CREATE INDEX connector_approvals_seat ON connector_approvals (seat_id, expires_at) WHERE state IN ('pending','approved');
CREATE INDEX connector_approvals_payload_expiry ON connector_approvals (expires_at) WHERE arguments IS NOT NULL;
CREATE INDEX connector_approvals_queue ON connector_approvals (organization_id, created_at) WHERE state = 'pending';

-- +goose Down
DROP TABLE connector_approvals;
ALTER TABLE organizations DROP COLUMN approval_epoch;
