package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const BoardMaxSubject = 240
const BoardMaxBody = 4096

type BoardPost struct {
	ID        string    `json:"post_id"`
	ThreadID  string    `json:"thread_id"`
	Store     string    `json:"store"`
	Author    string    `json:"author_seat"`
	AuthorID  string    `json:"author_seat_id"`
	Subject   string    `json:"subject"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

type BoardCursor struct {
	CreatedAt time.Time `json:"created_at"`
	ID        string    `json:"id"`
}

type BoardWrite struct {
	OrganizationID string
	StoreIDs       []string
	ThreadID       string
	RequestID      string
	Subject        string
	Body           string
}

type BoardQuery struct {
	OrganizationID string
	StoreIDs       []string
	ThreadID       string
	Search         string
	After          *BoardCursor
	Limit          int
}

func (s *Store) SharedBoardStoreIDs(ctx context.Context, orgID string, keys []string) (map[string]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT ms.key, ms.id FROM memory_stores ms
		JOIN organizations o ON o.id = ms.organization_id
		WHERE ms.organization_id = $1 AND ms.key = ANY($2) AND ms.retired_at IS NULL AND ms.owner_seat_id IS NULL AND o.deleted_at IS NULL`, orgID, keys)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, id string
		if err := rows.Scan(&k, &id); err != nil {
			return nil, err
		}
		out[k] = id
	}
	return out, rows.Err()
}

const boardColumns = `p.id, p.thread_id, ms.key, a.key, a.id, root.subject, p.body, p.created_at`
const boardFrom = ` FROM board_posts p
	JOIN board_posts root ON root.id = p.thread_id AND root.organization_id = p.organization_id AND root.store_id = p.store_id
	JOIN memory_stores ms ON ms.id = p.store_id AND ms.organization_id = p.organization_id
	JOIN seats a ON a.id = p.author_seat_id AND a.organization_id = p.organization_id
	JOIN organizations o ON o.id = p.organization_id AND o.deleted_at IS NULL
	WHERE p.organization_id = $1 AND p.store_id = ANY($2) AND ms.retired_at IS NULL AND ms.owner_seat_id IS NULL`

func scanBoardPost(row pgx.Row) (*BoardPost, error) {
	p := &BoardPost{}
	err := row.Scan(&p.ID, &p.ThreadID, &p.Store, &p.Author, &p.AuthorID, &p.Subject, &p.Body, &p.CreatedAt)
	return p, notFound(err)
}

func (s *Store) BoardPost(ctx context.Context, orgID, id string, storeIDs []string) (*BoardPost, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, ErrNotFound
	}
	return scanBoardPost(s.pool.QueryRow(ctx, `SELECT `+boardColumns+boardFrom+` AND p.id = $3`, orgID, storeIDs, id))
}

func (s *Store) AppendBoardPost(ctx context.Context, f Fence, in BoardWrite) (*BoardPost, error) {
	encodedBody, _ := json.Marshal(in.Body)
	if strings.TrimSpace(in.Body) == "" || len(in.Body) > BoardMaxBody || len(encodedBody) > 10<<10 || strings.ContainsRune(in.Body, 0) {
		return nil, fmt.Errorf("%w: body must contain 1-%d bytes and fit in a bounded JSON result", ErrInvalid, BoardMaxBody)
	}
	if _, err := uuid.Parse(in.RequestID); err != nil {
		return nil, fmt.Errorf("%w: request_id must be a UUID", ErrInvalid)
	}
	if in.ThreadID == "" {
		if len(in.StoreIDs) != 1 || strings.TrimSpace(in.Subject) == "" || len(in.Subject) > BoardMaxSubject || strings.ContainsRune(in.Subject, 0) {
			return nil, fmt.Errorf("%w: a new thread needs one store and a subject of 1-%d bytes", ErrInvalid, BoardMaxSubject)
		}
	} else {
		if _, err := uuid.Parse(in.ThreadID); err != nil || in.Subject != "" {
			return nil, ErrNotFound
		}
	}

	id := uuid.NewString()
	var out *BoardPost
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		var author string
		if err := tx.QueryRow(ctx, `SELECT s.id FROM seats s JOIN organizations o ON o.id = s.organization_id
			WHERE s.id = $1 AND s.organization_id = $2 AND s.retired_at IS NULL AND o.deleted_at IS NULL FOR SHARE OF s`,
			f.SeatID, in.OrganizationID).Scan(&author); err != nil {
			return notFound(err)
		}
		if err := checkFence(ctx, tx, f); err != nil {
			return err
		}

		var storeID, threadID string
		if in.ThreadID == "" {
			threadID = id
			err := tx.QueryRow(ctx, `SELECT id FROM memory_stores WHERE organization_id = $1 AND id = $2
				AND retired_at IS NULL AND owner_seat_id IS NULL FOR SHARE`, in.OrganizationID, in.StoreIDs[0]).Scan(&storeID)
			if err != nil {
				return notFound(err)
			}
		} else {
			err := tx.QueryRow(ctx, `SELECT p.store_id, p.id FROM board_posts p
				JOIN memory_stores ms ON ms.id = p.store_id AND ms.organization_id = p.organization_id
				WHERE p.organization_id = $1 AND p.store_id = ANY($2) AND p.id = $3 AND p.id = p.thread_id
				AND ms.retired_at IS NULL AND ms.owner_seat_id IS NULL FOR SHARE OF ms`,
				in.OrganizationID, in.StoreIDs, in.ThreadID).Scan(&storeID, &threadID)
			if err != nil {
				return notFound(err)
			}
		}
		var savedID string
		err := tx.QueryRow(ctx, `INSERT INTO board_posts (id, organization_id, store_id, thread_id, author_seat_id,
			author_generation, request_id, subject, body) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
			ON CONFLICT (organization_id, author_seat_id, request_id) DO NOTHING RETURNING id`,
			id, in.OrganizationID, storeID, threadID, author, f.Generation, in.RequestID, in.Subject, in.Body).Scan(&savedID)
		if errors.Is(err, pgx.ErrNoRows) {
			var savedStore, savedThread, savedSubject, savedBody string
			err := tx.QueryRow(ctx, `SELECT id, store_id, thread_id, subject, body FROM board_posts
				WHERE organization_id = $1 AND author_seat_id = $2 AND request_id = $3`,
				in.OrganizationID, author, in.RequestID).Scan(&savedID, &savedStore, &savedThread, &savedSubject, &savedBody)
			if err != nil {
				return err
			}
			if in.ThreadID == "" {
				threadID = savedID
			}
			if savedStore != storeID || savedThread != threadID || savedSubject != in.Subject || savedBody != in.Body {
				return fmt.Errorf("%w: request_id was already used for a different board post", ErrConflict)
			}
		} else if err != nil {
			return err
		}
		out, err = scanBoardPost(tx.QueryRow(ctx, `SELECT `+boardColumns+boardFrom+` AND p.id = $3`,
			in.OrganizationID, []string{storeID}, savedID))
		return err
	})
	return out, err
}

func (s *Store) BoardPosts(ctx context.Context, q BoardQuery) ([]BoardPost, error) {
	if q.Limit <= 0 || q.Limit > 51 {
		return nil, fmt.Errorf("%w: invalid board page size", ErrInvalid)
	}
	if q.ThreadID != "" && q.Search != "" {
		return nil, fmt.Errorf("%w: thread and search cannot be combined", ErrInvalid)
	}
	columns := boardColumns
	sql := boardFrom
	args := []any{q.OrganizationID, q.StoreIDs}
	order, comparison := "DESC", "<"
	switch {
	case q.ThreadID != "":
		if _, err := uuid.Parse(q.ThreadID); err != nil {
			return nil, ErrNotFound
		}
		sql += " AND p.thread_id = $3"
		args = append(args, q.ThreadID)
		order, comparison = "ASC", ">"
	case q.Search != "":
		sql += " AND p.search @@ websearch_to_tsquery('english', $3)"
		args = append(args, q.Search)
		columns = strings.Replace(columns, "p.body", "ts_headline('english', p.body, websearch_to_tsquery('english', $3), 'MaxWords=30, MinWords=8')", 1)
	default:
		sql += " AND p.id = p.thread_id"
	}
	if q.After != nil {
		if _, err := uuid.Parse(q.After.ID); err != nil || q.After.CreatedAt.IsZero() {
			return nil, fmt.Errorf("%w: invalid board cursor", ErrInvalid)
		}
		sql += fmt.Sprintf(" AND (p.created_at, p.id) %s ($%d, $%d::uuid)", comparison, len(args)+1, len(args)+2)
		args = append(args, q.After.CreatedAt, q.After.ID)
	}
	sql += fmt.Sprintf(" ORDER BY p.created_at %s, p.id %s LIMIT $%d", order, order, len(args)+1)
	args = append(args, q.Limit)
	rows, err := s.pool.Query(ctx, "SELECT "+columns+sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BoardPost{}
	for rows.Next() {
		p, err := scanBoardPost(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}
