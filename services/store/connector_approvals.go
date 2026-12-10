package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type ApprovalNeeded struct{ ID, State string }

func (a *ApprovalNeeded) Error() string { return "connector approval " + a.State + " (" + a.ID + ")" }

type connectorPolicy struct {
	required        bool
	epoch, revision int64
}

// Serialize admission against operator policy sync. The request's identity,
// scope and canonical arguments came from authenticated platform code.
func lockConnectorPolicy(ctx context.Context, tx pgx.Tx, f Fence, in NewOperation) (p connectorPolicy, err error) {
	if f.SeatID != in.SeatID {
		return p, ErrFenced
	}
	err = tx.QueryRow(ctx, `SELECT COALESCE((o.manifest->'spec'->'connections'->($3::text)->'approval_operations') ? $4, false),
		o.approval_epoch,s.policy_revision FROM organizations o JOIN seats s ON s.organization_id=o.id
		WHERE o.id=$1 AND s.id=$2 AND o.deleted_at IS NULL AND s.retired_at IS NULL FOR SHARE OF o,s`,
		in.OrganizationID, in.SeatID, in.Connection, in.Operation).Scan(&p.required, &p.epoch, &p.revision)
	if err == nil && in.PolicyRevision != 0 && p.revision != in.PolicyRevision {
		return p, ErrFenced
	}
	return p, notFound(err)
}

func admitConnectorAction(ctx context.Context, tx pgx.Tx, f Fence, in NewOperation, p connectorPolicy) (string, *ApprovalNeeded, error) {
	if _, err := uuid.Parse(in.ExecutionID); err != nil || p.revision != in.PolicyRevision || !json.Valid(in.Arguments) {
		return "", nil, ErrFenced
	}
	var active bool
	err := tx.QueryRow(ctx, `SELECT true FROM executions WHERE id=$1 AND seat_id=$2 AND lease_generation=$3 AND state='running' FOR SHARE`,
		in.ExecutionID, in.SeatID, f.Generation).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, ErrFenced
	}
	if err != nil {
		return "", nil, err
	}
	if in.WorkerID != "" {
		err = tx.QueryRow(ctx, `SELECT true FROM task_runs WHERE id=$1 AND parent_seat_id=$2 AND parent_execution_id=$3 AND parent_generation=$4 AND state='running' AND deadline>clock_timestamp() FOR SHARE`, in.WorkerID, in.SeatID, in.ExecutionID, f.Generation).Scan(&active)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil, ErrFenced
		}
		if err != nil {
			return "", nil, err
		}
	}
	// The encoding is length-delimited by JSON syntax, including the idempotency
	// key. Reusing an approval with another key cannot create a second effect.
	data, err := json.Marshal([]any{in.OrganizationID, in.SeatID, in.ExecutionID, in.WorkerID, f.Generation, p.revision, p.epoch,
		in.Connection, in.Operation, in.Target, in.RequestHash, in.IdempotencyKey})
	if err != nil {
		return "", nil, err
	}
	h := sha256.Sum256(data)
	hash := hex.EncodeToString(h[:])
	// Serialize protected admissions per seat to bound its outstanding review
	// payloads and to make identical concurrent requests share one decision.
	_, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "connector-approvals:"+in.SeatID)
	if err != nil {
		return "", nil, err
	}
	var id, state string
	err = tx.QueryRow(ctx, `SELECT id,state FROM connector_approvals WHERE binding_hash=$1
		AND (expires_at>clock_timestamp() OR state='consumed') ORDER BY created_at DESC LIMIT 1 FOR UPDATE`, hash).Scan(&id, &state)
	if errors.Is(err, pgx.ErrNoRows) {
		var outstanding int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM connector_approvals
			WHERE seat_id=$1 AND expires_at>clock_timestamp() AND state IN ('pending','approved')`, in.SeatID).Scan(&outstanding); err != nil {
			return "", nil, err
		}
		if outstanding >= 32 {
			return "", nil, fmt.Errorf("%w: seat already has 32 outstanding connector approvals", ErrConflict)
		}
		id, state = uuid.NewString(), "pending"
		_, err = tx.Exec(ctx, `INSERT INTO connector_approvals(id,binding_hash,organization_id,seat_id,execution_id,worker_id,generation,
			policy_revision,approval_epoch,connection,operation,target,arguments)
			VALUES($1,$2,$3,$4,$5,NULLIF($6,'')::uuid,$7,$8,$9,$10,$11,$12,$13)`,
			id, hash, in.OrganizationID, in.SeatID, in.ExecutionID, in.WorkerID, f.Generation, p.revision, p.epoch, in.Connection, in.Operation, in.Target, []byte(in.Arguments))
	}
	if err != nil {
		return "", nil, err
	}
	if state != "approved" && state != "consumed" {
		return "", &ApprovalNeeded{ID: id, State: state}, nil
	}
	return id, nil, nil
}

// Advance an approved action and the existing operation ledger atomically.
// A consumed approval permits only a read-back of its original operation.
func consumeConnectorApproval(ctx context.Context, tx pgx.Tx, id, operationID string, created bool) error {
	tag, err := tx.Exec(ctx, `UPDATE connector_approvals SET state='consumed',operation_id=$2 WHERE id=$1
		AND ((state='approved' AND expires_at>clock_timestamp()) OR (state='consumed' AND operation_id=$2 AND NOT $3))`, id, operationID, created)
	if err == nil && tag.RowsAffected() != 1 {
		return ErrConflict
	}
	return err
}

type ConnectorApproval struct {
	ID             string          `json:"id"`
	BindingHash    string          `json:"binding_hash"`
	OrganizationID string          `json:"organization_id"`
	Namespace      string          `json:"namespace"`
	Organization   string          `json:"organization"`
	Seat           string          `json:"seat"`
	Generation     int64           `json:"generation"`
	PolicyEpoch    int64           `json:"policy_epoch"`
	DecidedBy      string          `json:"decided_by,omitempty"`
	DecidedAt      *time.Time      `json:"decided_at,omitempty"`
	SeatID         string          `json:"seat_id"`
	ExecutionID    string          `json:"execution_id"`
	WorkerID       string          `json:"worker_id,omitempty"`
	PolicyRevision int64           `json:"policy_revision"`
	Connection     string          `json:"connection"`
	Operation      string          `json:"operation"`
	Target         string          `json:"target"`
	Arguments      json.RawMessage `json:"arguments,omitempty"`
	ExpiresAt      time.Time       `json:"expires_at"`
	State          string          `json:"state"`
}

// Only the named human reviewers on the current connection can inspect or decide.
// A policy edit invalidates every prior decision, including edit-and-restore.
const currentApproval = ` FROM connector_approvals a JOIN organizations o ON o.id=a.organization_id
	JOIN seats s ON s.id=a.seat_id
	WHERE o.deleted_at IS NULL AND s.retired_at IS NULL AND o.approval_epoch=a.approval_epoch AND s.policy_revision=a.policy_revision
	AND (o.manifest->'spec'->'connections'->a.connection->'approval_reviewers') ? $1`

func (s *Store) ConnectorApprovals(ctx context.Context, reviewer, id string) ([]ConnectorApproval, error) {
	query := `SELECT a.id,a.binding_hash,a.organization_id,a.seat_id,a.execution_id,COALESCE(a.worker_id::text,''),a.policy_revision,
	a.connection,a.operation,a.target,CASE WHEN $2='' THEN NULL ELSE a.arguments END,a.expires_at,a.state,
	o.namespace,o.key,s.key,a.generation,a.approval_epoch,COALESCE(a.decided_by,''),a.decided_at` + currentApproval
	if id != "" {
		if _, err := uuid.Parse(id); err != nil {
			return nil, ErrNotFound
		}
		query += ` AND a.id::text=$2`
	} else {
		query += ` AND a.state='pending' AND a.expires_at>clock_timestamp() ORDER BY a.created_at LIMIT 100`
	}
	rows, err := s.pool.Query(ctx, query, reviewer, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ConnectorApproval{}
	for rows.Next() {
		var a ConnectorApproval
		if err := rows.Scan(&a.ID, &a.BindingHash, &a.OrganizationID, &a.SeatID, &a.ExecutionID, &a.WorkerID, &a.PolicyRevision, &a.Connection, &a.Operation, &a.Target, &a.Arguments, &a.ExpiresAt, &a.State, &a.Namespace, &a.Organization, &a.Seat, &a.Generation, &a.PolicyEpoch, &a.DecidedBy, &a.DecidedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if id != "" && len(out) == 0 {
		return nil, ErrNotFound
	}
	return out, nil
}

func (s *Store) DecideConnectorApproval(ctx context.Context, reviewer, id, binding, decision string) error {
	if decision != "approved" && decision != "denied" {
		return fmt.Errorf("%w: invalid decision", ErrInvalid)
	}
	if _, err := uuid.Parse(id); err != nil {
		return ErrNotFound
	}
	tag, err := s.pool.Exec(ctx, `UPDATE connector_approvals SET state=$4,decided_by=$1,decided_at=now()
	WHERE id=(SELECT a.id`+currentApproval+` AND a.id=$2 AND a.binding_hash=$3 FOR SHARE OF o,s)
	AND state='pending' AND expires_at>clock_timestamp()`, reviewer, id, binding, decision)
	if err == nil && tag.RowsAffected() != 1 {
		return ErrNotFound
	}
	return err
}

// PruneConnectorApprovalArguments keeps decision metadata for audit while bounding
// retention of private connector payloads after the review window.
func (s *Store) PruneConnectorApprovalArguments(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `UPDATE connector_approvals SET arguments=NULL WHERE id IN
		(SELECT id FROM connector_approvals WHERE arguments IS NOT NULL AND expires_at<=now()
		 ORDER BY expires_at LIMIT 1000 FOR UPDATE SKIP LOCKED)`)
	return err
}
