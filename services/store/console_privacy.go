package store

import "context"

// ConsolePrivateMessageIDs identifies private conversation trigger messages
// so the operator summaries can withhold their contents.
func (s *Store) ConsolePrivateMessageIDs(ctx context.Context, ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	q := `SELECT m.id::text FROM messages m JOIN conversations c ON c.id=m.conversation_id
		WHERE m.id = ANY($1::uuid[]) AND c.kind IN ('human','external')`
	rows, err := s.pool.Query(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}
