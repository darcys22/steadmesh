-- +goose Up
CREATE TABLE component_verifications (
    organization_id uuid NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    adapter text NOT NULL,
    manifest_digest text NOT NULL,
    report jsonb NOT NULL,
    checked_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (organization_id, adapter)
);

ALTER TABLE outbox
    ADD COLUMN adapter text NOT NULL DEFAULT '',
    ADD COLUMN target_pinned boolean NOT NULL DEFAULT false,
    ADD COLUMN recipient_account text NOT NULL DEFAULT '',
    ADD COLUMN recipient_external_user text NOT NULL DEFAULT '',
    ADD COLUMN recipient_seat text NOT NULL DEFAULT '';
UPDATE outbox ob SET adapter = COALESCE(o.manifest->'spec'->'connections'->ob.connection->>'adapter', '')
FROM organizations o WHERE o.id = ob.organization_id;

-- +goose Down
ALTER TABLE outbox
    DROP COLUMN recipient_seat,
    DROP COLUMN recipient_external_user,
    DROP COLUMN recipient_account,
    DROP COLUMN target_pinned,
    DROP COLUMN adapter;
DROP TABLE component_verifications;
