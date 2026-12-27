package store

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/darcys22/steadmesh/pkg/runtimeapi"
)

const consoleProjectPageMax = 50
const consoleProjectStoreMax = 1000
const consoleProjectHistoryMax = 100
const consoleMemoryTextMax = 256 << 10

type ConsoleProjectFilter struct {
	Store        string
	Query        string
	Cursor       string
	Limit        int
	Compartments []string
}

// The pinned compartment, not the current declaration alone, governs
// access. The default is always allowed; extra labels are operator policy,
// never taken from a request. A missing policy row fails closed.
const consoleProjectStoresFrom = ` FROM memory_stores ms
	JOIN organizations o ON o.id = ms.organization_id AND o.deleted_at IS NULL
	JOIN resource_flow_compartments f ON f.organization_id = ms.organization_id AND f.resource = 'memory:' || ms.key
	WHERE ms.organization_id = $1 AND ms.retired_at IS NULL AND ms.owner_seat_id IS NULL AND f.compartment = ANY($2::text[])`

const consoleProjectStoreCTE = `WITH project_stores AS (SELECT ms.id, ms.key` + consoleProjectStoresFrom + `) `

func projectCompartments(extra []string) []string {
	out := append([]string{""}, extra...)
	slices.Sort(out)
	return slices.Compact(out)
}

func (s *Store) consoleProjectStores(ctx context.Context, orgID string, compartments []string, selected string) ([]string, error) {
	if _, err := uuid.Parse(orgID); err != nil {
		return nil, ErrNotFound
	}
	var exists bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM organizations WHERE id = $1 AND deleted_at IS NULL)`, orgID).Scan(&exists); err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrNotFound
	}
	rows, err := s.pool.Query(ctx, `SELECT ms.key`+consoleProjectStoresFrom+` ORDER BY ms.key LIMIT $3`,
		orgID, compartments, consoleProjectStoreMax)
	if err != nil {
		return nil, err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	if selected != "" && !slices.Contains(names, selected) {
		// A selected key may lie beyond the bounded discovery list.
		if err := s.pool.QueryRow(ctx, `SELECT ms.key`+consoleProjectStoresFrom+` AND ms.key = $3`,
			orgID, compartments, selected).Scan(&selected); err != nil {
			return nil, notFound(err)
		}
		if len(names) == consoleProjectStoreMax {
			names = names[:len(names)-1]
		}
		names = append(names, selected)
		slices.Sort(names)
	}
	if names == nil {
		names = []string{}
	}
	return names, nil
}

func validateConsoleProjectPage(filter ConsoleProjectFilter) (*BoardCursor, error) {
	if filter.Limit <= 0 || filter.Limit > consoleProjectPageMax || len(filter.Store) > 63 || len(filter.Query) > 1024 ||
		strings.ContainsRune(filter.Store, 0) || strings.ContainsRune(filter.Query, 0) {
		return nil, fmt.Errorf("%w: invalid project page filter", ErrInvalid)
	}
	if filter.Cursor == "" {
		return nil, nil
	}
	if len(filter.Cursor) > 512 {
		return nil, fmt.Errorf("%w: invalid cursor", ErrInvalid)
	}
	raw, err := base64.RawURLEncoding.DecodeString(filter.Cursor)
	c := &BoardCursor{}
	if err != nil || json.Unmarshal(raw, c) != nil || c.CreatedAt.IsZero() {
		return nil, fmt.Errorf("%w: invalid cursor", ErrInvalid)
	}
	if _, err := uuid.Parse(c.ID); err != nil {
		return nil, fmt.Errorf("%w: invalid cursor", ErrInvalid)
	}
	return c, nil
}

func consoleProjectCursor(id string, at time.Time) string {
	raw, _ := json.Marshal(BoardCursor{ID: id, CreatedAt: at})
	return base64.RawURLEncoding.EncodeToString(raw)
}

func projectCursorArgs(after *BoardCursor) (any, any) {
	if after == nil {
		return nil, nil
	}
	return after.CreatedAt, after.ID
}

const consoleBoardFrom = ` FROM board_posts p
	JOIN project_stores ms ON ms.id = p.store_id
	JOIN board_posts root ON root.id = p.thread_id AND root.organization_id = p.organization_id AND root.store_id = p.store_id
	JOIN seats a ON a.id = p.author_seat_id AND a.organization_id = p.organization_id
	WHERE p.organization_id = $1`

const consoleBoardColumns = `p.id, p.thread_id, ms.key, a.key, root.subject, left(p.body, 4096), p.created_at`

func scanConsoleBoardPost(row pgx.CollectableRow) (runtimeapi.ConsoleBoardPost, error) {
	var p runtimeapi.ConsoleBoardPost
	err := row.Scan(&p.ID, &p.ThreadID, &p.Store, &p.Author, &p.Subject, &p.Body, &p.CreatedAt)
	return p, err
}

func (s *Store) ConsoleProjectBoard(ctx context.Context, orgID string, filter ConsoleProjectFilter) (*runtimeapi.ConsoleBoardPage, error) {
	after, err := validateConsoleProjectPage(filter)
	if err != nil {
		return nil, err
	}
	compartments := projectCompartments(filter.Compartments)
	stores, err := s.consoleProjectStores(ctx, orgID, compartments, filter.Store)
	if err != nil {
		return nil, err
	}
	at, id := projectCursorArgs(after)
	rows, err := s.pool.Query(ctx, consoleProjectStoreCTE+`SELECT p.id, p.thread_id, ms.key, a.key, root.subject,
		CASE WHEN $4::text = '' THEN left(p.body, 4096)
			ELSE left(ts_headline('english', p.body, websearch_to_tsquery('english', $4),
				'StartSel=[,StopSel=],MaxWords=30,MinWords=8'), 2048) END, p.created_at`+consoleBoardFrom+`
		AND ($3::text = '' OR ms.key = $3)
		AND (($4::text = '' AND p.id = p.thread_id) OR ($4::text <> '' AND p.search @@ websearch_to_tsquery('english', $4)))
		AND ($5::timestamptz IS NULL OR (p.created_at, p.id) < ($5, $6::uuid))
		ORDER BY p.created_at DESC, p.id DESC LIMIT $7`, orgID, compartments, filter.Store, filter.Query, at, id, filter.Limit+1)
	if err != nil {
		return nil, err
	}
	posts, err := pgx.CollectRows(rows, scanConsoleBoardPost)
	if err != nil {
		return nil, err
	}
	return consoleBoardPage(stores, posts, filter.Limit), nil
}

func (s *Store) ConsoleProjectBoardThread(ctx context.Context, orgID, threadID string, filter ConsoleProjectFilter) (*runtimeapi.ConsoleBoardPage, error) {
	if _, err := uuid.Parse(threadID); err != nil {
		return nil, ErrNotFound
	}
	if filter.Query != "" || filter.Store != "" {
		return nil, fmt.Errorf("%w: thread view takes cursor and limit only", ErrInvalid)
	}
	after, err := validateConsoleProjectPage(filter)
	if err != nil {
		return nil, err
	}
	compartments := projectCompartments(filter.Compartments)
	if _, err := uuid.Parse(orgID); err != nil {
		return nil, ErrNotFound
	}
	var root runtimeapi.ConsoleBoardPost
	err = s.pool.QueryRow(ctx, consoleProjectStoreCTE+`SELECT `+consoleBoardColumns+consoleBoardFrom+`
		AND p.id = $3 AND p.id = p.thread_id`, orgID, compartments, threadID).
		Scan(&root.ID, &root.ThreadID, &root.Store, &root.Author, &root.Subject, &root.Body, &root.CreatedAt)
	if err != nil {
		return nil, notFound(err)
	}
	at, id := projectCursorArgs(after)
	rows, err := s.pool.Query(ctx, consoleProjectStoreCTE+`SELECT `+consoleBoardColumns+consoleBoardFrom+`
		AND p.thread_id = $3 AND p.id <> p.thread_id
		AND ($4::timestamptz IS NULL OR (p.created_at, p.id) > ($4, $5::uuid))
		ORDER BY p.created_at, p.id LIMIT $6`, orgID, compartments, threadID, at, id, filter.Limit+1)
	if err != nil {
		return nil, err
	}
	posts, err := pgx.CollectRows(rows, scanConsoleBoardPost)
	if err != nil {
		return nil, err
	}
	page := consoleBoardPage([]string{root.Store}, posts, filter.Limit)
	page.Thread = &root
	return page, nil
}

func consoleBoardPage(stores []string, posts []runtimeapi.ConsoleBoardPost, limit int) *runtimeapi.ConsoleBoardPage {
	if posts == nil {
		posts = []runtimeapi.ConsoleBoardPost{}
	}
	p := &runtimeapi.ConsoleBoardPage{Stores: stores, Posts: posts}
	if len(posts) > limit {
		p.Posts = posts[:limit]
		last := p.Posts[len(p.Posts)-1]
		p.NextCursor = consoleProjectCursor(last.ID, last.CreatedAt)
	}
	return p
}

func (s *Store) ConsoleProjectMemory(ctx context.Context, orgID string, filter ConsoleProjectFilter) (*runtimeapi.ConsoleMemoryPage, error) {
	after, err := validateConsoleProjectPage(filter)
	if err != nil {
		return nil, err
	}
	compartments := projectCompartments(filter.Compartments)
	stores, err := s.consoleProjectStores(ctx, orgID, compartments, filter.Store)
	if err != nil {
		return nil, err
	}
	at, id := projectCursorArgs(after)
	rows, err := s.pool.Query(ctx, consoleProjectStoreCTE+`SELECT r.id, ms.key, r.path, a.key, r.revision, r.updated_at,
		CASE WHEN $4::text = '' THEN left(r.body, 512)
			ELSE left(ts_headline('english', r.body, websearch_to_tsquery('english', $4),
				'StartSel=[,StopSel=],MaxFragments=2,MaxWords=25,MinWords=8'), 1024) END
		FROM memory_records r JOIN project_stores ms ON ms.id = r.store_id
		JOIN seats a ON a.id = r.author_seat_id AND a.organization_id = r.organization_id
		WHERE r.organization_id = $1 AND r.kind = 'note' AND NOT r.archived
		AND ($3::text = '' OR ms.key = $3)
		AND ($4::text = '' OR r.search @@ websearch_to_tsquery('english', $4))
		AND ($5::timestamptz IS NULL OR (r.updated_at, r.id) < ($5, $6::uuid))
		ORDER BY r.updated_at DESC, r.id DESC LIMIT $7`, orgID, compartments, filter.Store, filter.Query, at, id, filter.Limit+1)
	if err != nil {
		return nil, err
	}
	records, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (runtimeapi.ConsoleMemoryRecord, error) {
		p := runtimeapi.ConsoleMemoryRecord{History: []runtimeapi.ConsoleMemoryRevision{}}
		err := row.Scan(&p.RecordID, &p.Store, &p.Path, &p.Author, &p.Revision, &p.UpdatedAt, &p.Snippet)
		return p, err
	})
	if err != nil {
		return nil, err
	}
	if records == nil {
		records = []runtimeapi.ConsoleMemoryRecord{}
	}
	page := &runtimeapi.ConsoleMemoryPage{Stores: stores, Records: records}
	if len(records) > filter.Limit {
		page.Records = records[:filter.Limit]
		last := page.Records[len(page.Records)-1]
		page.NextCursor = consoleProjectCursor(last.RecordID, last.UpdatedAt)
	}
	return page, nil
}

func (s *Store) ConsoleProjectMemoryRecord(ctx context.Context, orgID, recordID string, revision int, extraCompartments []string) (*runtimeapi.ConsoleMemoryRecord, error) {
	for _, id := range []string{orgID, recordID} {
		if _, err := uuid.Parse(id); err != nil {
			return nil, ErrNotFound
		}
	}
	if revision < 0 || int64(revision) > 2147483647 {
		return nil, fmt.Errorf("%w: invalid revision", ErrInvalid)
	}
	compartments := projectCompartments(extraCompartments)
	out := &runtimeapi.ConsoleMemoryRecord{History: []runtimeapi.ConsoleMemoryRevision{}}

	// A read-only repeatable snapshot keeps the selected text and history
	// consistent even if the note is revised or archived during the read.
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		sql := consoleProjectStoreCTE + `SELECT r.id, ms.key, r.path, a.key, r.revision, r.updated_at,
			left(r.body, $4), char_length(r.body) > $4
			FROM memory_records r JOIN project_stores ms ON ms.id = r.store_id
			JOIN seats a ON a.id = r.author_seat_id AND a.organization_id = r.organization_id
			WHERE r.organization_id = $1 AND r.kind = 'note' AND NOT r.archived AND r.id = $3`
		args := []any{orgID, compartments, recordID, consoleMemoryTextMax}
		if revision != 0 {
			sql = consoleProjectStoreCTE + `SELECT r.id, ms.key, v.path, a.key, v.revision, v.created_at,
				left(v.body, $4), char_length(v.body) > $4
				FROM memory_records r JOIN project_stores ms ON ms.id = r.store_id
				JOIN memory_revisions v ON v.record_id = r.id AND v.store_id = r.store_id
				JOIN seats a ON a.id = v.author_seat_id AND a.organization_id = r.organization_id
				WHERE r.organization_id = $1 AND r.kind = 'note' AND NOT r.archived AND r.id = $3
				AND v.revision = $5 AND NOT v.archived`
			args = append(args, revision)
		}
		if err := tx.QueryRow(ctx, sql, args...).Scan(&out.RecordID, &out.Store, &out.Path, &out.Author,
			&out.Revision, &out.UpdatedAt, &out.Text, &out.TextTruncated); err != nil {
			return notFound(err)
		}
		rows, err := tx.Query(ctx, consoleProjectStoreCTE+`SELECT v.revision, a.key, v.created_at
			FROM memory_records r JOIN project_stores ms ON ms.id = r.store_id
			JOIN memory_revisions v ON v.record_id = r.id AND v.store_id = r.store_id
			JOIN seats a ON a.id = v.author_seat_id AND a.organization_id = r.organization_id
			WHERE r.organization_id = $1 AND r.kind = 'note' AND NOT r.archived AND r.id = $3 AND NOT v.archived
			ORDER BY v.revision DESC LIMIT $4`, orgID, compartments, recordID, consoleProjectHistoryMax)
		if err != nil {
			return err
		}
		out.History, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (runtimeapi.ConsoleMemoryRevision, error) {
			var v runtimeapi.ConsoleMemoryRevision
			err := row.Scan(&v.Revision, &v.Author, &v.CreatedAt)
			return v, err
		})
		if out.History == nil {
			out.History = []runtimeapi.ConsoleMemoryRevision{}
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
