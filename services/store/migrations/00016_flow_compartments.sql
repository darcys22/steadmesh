-- +goose Up
-- Resource keys survive retirement and retain-on-delete. A key cannot change
-- confidentiality compartments while data or downstream identities may survive.
CREATE TABLE resource_flow_compartments (
    organization_id uuid NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    resource text NOT NULL,
    compartment text NOT NULL,
    PRIMARY KEY (organization_id, resource)
);

INSERT INTO resource_flow_compartments (organization_id, resource, compartment)
SELECT o.id, r.kind || ':' || k.key, ''
FROM organizations o
CROSS JOIN (VALUES ('seat','seats'), ('team','teams'), ('memory','memory_stores'),
                   ('workspace','shared_workspaces'), ('connection','connections'),
                   ('binding','channel_bindings')) r(kind, field)
CROSS JOIN LATERAL jsonb_object_keys(o.manifest->'spec'->r.field) k(key)
UNION
SELECT organization_id, 'seat:' || key, '' FROM seats
UNION
SELECT organization_id, 'memory:' || key, '' FROM memory_stores
UNION
SELECT organization_id, 'team:' || team_key, '' FROM team_missions
UNION
SELECT o.id, 'credential:' || (c.value->>'secret_ref'), '' FROM organizations o
CROSS JOIN LATERAL jsonb_each(o.manifest->'spec'->'connections') c
WHERE c.value->>'secret_ref' <> ''
UNION
SELECT o.id, 'account:' || (c.value->>'adapter') || ':' || (c.value->>'account_id'), '' FROM organizations o
CROSS JOIN LATERAL jsonb_each(o.manifest->'spec'->'connections') c
WHERE c.value->>'account_id' <> '';

-- +goose Down
DROP TABLE resource_flow_compartments;
