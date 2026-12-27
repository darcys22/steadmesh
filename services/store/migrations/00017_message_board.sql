-- +goose Up
CREATE TABLE board_posts (
    id uuid PRIMARY KEY,
    organization_id uuid NOT NULL REFERENCES organizations(id),
    store_id uuid NOT NULL REFERENCES memory_stores(id) ON DELETE CASCADE,
    thread_id uuid NOT NULL REFERENCES board_posts(id) ON DELETE CASCADE,
    author_seat_id uuid NOT NULL REFERENCES seats(id),
    author_generation bigint NOT NULL,
    request_id uuid NOT NULL,
    subject text NOT NULL DEFAULT '',
    body text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    search tsvector GENERATED ALWAYS AS (
        setweight(to_tsvector('english', subject), 'A') ||
        setweight(to_tsvector('english', body), 'B')) STORED,
    CHECK ((id = thread_id AND subject <> '') OR (id <> thread_id AND subject = '')),
    UNIQUE (organization_id, author_seat_id, request_id)
);
CREATE INDEX board_posts_store ON board_posts (organization_id, store_id, created_at DESC, id DESC);
CREATE INDEX board_posts_thread ON board_posts (organization_id, thread_id, created_at, id);
CREATE INDEX board_posts_search ON board_posts USING gin (search);

-- +goose Down
DROP TABLE board_posts;
