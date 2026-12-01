package memory

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/pkg/errors"
)

// ActorKind names who caused an event.
const (
	ActorUser   = "user"
	ActorAgent  = "agent"
	ActorModel  = "model"
	ActorDream  = "dream"
	ActorSystem = "system"
	ActorImport = "import"
)

// InterfaceName names how the change arrived.
const (
	InterfaceGUI    = "gui"
	InterfaceAPI    = "api"
	InterfaceMCP    = "mcp"
	InterfaceWorker = "worker"
	InterfaceSystem = "system"
	InterfaceImport = "import"
)

// AuditEntry describes an event to append. Detail is a map of identifiers,
// counts and hashes; it must never contain source text or a credential.
type AuditEntry struct {
	ActorKind     string
	ActorID       string
	Interface     string
	Action        string
	TargetKind    string
	TargetID      string
	BeforeHash    string
	AfterHash     string
	Detail        map[string]any
	CorrelationID string
}

// AppendAudit writes one append-only event. The table's triggers reject updates
// and deletes, so a caller cannot rewrite history even by mistake.
func (d *Database) AppendAudit(ctx context.Context, entry AuditEntry) (*AuditEvent, error) {
	id, err := d.appendAuditRow(ctx, d.db, d.now().Unix(), entry)
	if err != nil {
		return nil, err
	}
	return d.GetAuditEvent(ctx, id)
}

// appendAuditTx writes the event in the caller's transaction, so a mutation and
// its audit record commit together or not at all.
func (d *Database) appendAuditTx(ctx context.Context, tx *sql.Tx, now int64, entry AuditEntry) (int64, error) {
	return d.appendAuditRow(ctx, tx, now, entry)
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func (d *Database) appendAuditRow(ctx context.Context, runner execer, now int64, entry AuditEntry) (int64, error) {
	if entry.Action == "" || entry.TargetKind == "" || entry.TargetID == "" {
		return 0, errors.New("audit action, target kind and target id are required")
	}
	actorKind := entry.ActorKind
	if actorKind == "" {
		actorKind = ActorSystem
	}
	iface := entry.Interface
	if iface == "" {
		iface = InterfaceSystem
	}
	detail := "{}"
	if len(entry.Detail) > 0 {
		encoded, err := json.Marshal(entry.Detail)
		if err != nil {
			return 0, errors.Wrap(err, "encode audit detail")
		}
		detail = string(encoded)
	}
	result, err := runner.ExecContext(ctx, `
INSERT INTO audit_event (ts, actor_kind, actor_id, interface, action, target_kind, target_id,
  before_hash, after_hash, detail, correlation_id)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		now, actorKind, entry.ActorID, iface, entry.Action, entry.TargetKind, entry.TargetID,
		entry.BeforeHash, entry.AfterHash, detail, entry.CorrelationID)
	if err != nil {
		return 0, errors.Wrap(err, "append audit event")
	}
	id, err := result.LastInsertId()
	if err != nil {
		return 0, errors.Wrap(err, "append audit event id")
	}
	return id, nil
}

// GetAuditEvent returns one event by id.
func (d *Database) GetAuditEvent(ctx context.Context, id int64) (*AuditEvent, error) {
	row := d.db.QueryRowContext(ctx, auditSelect+` WHERE id = ?`, id)
	event, err := scanAudit(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.Wrapf(err, "get audit event %d", id)
	}
	return event, nil
}

const auditSelect = `
SELECT id, ts, actor_kind, actor_id, interface, action, target_kind, target_id,
  before_hash, after_hash, detail, correlation_id
FROM audit_event`

// ListAudit returns events newest first.
func (d *Database) ListAudit(ctx context.Context, find FindAudit) ([]*AuditEvent, error) {
	query := auditSelect
	clauses := make([]string, 0, 3)
	args := make([]any, 0, 5)
	if find.TargetKind != nil {
		clauses = append(clauses, "target_kind = ?")
		args = append(args, *find.TargetKind)
	}
	if find.TargetID != nil {
		clauses = append(clauses, "target_id = ?")
		args = append(args, *find.TargetID)
	}
	if find.Action != nil {
		clauses = append(clauses, "action = ?")
		args = append(args, *find.Action)
	}
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	query += " ORDER BY id DESC"
	limit := 100
	if find.Limit != nil {
		limit = *find.Limit
	}
	query += " LIMIT ?"
	args = append(args, limit)
	if find.Offset != nil {
		query += " OFFSET ?"
		args = append(args, *find.Offset)
	}
	rows, err := d.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrap(err, "list audit events")
	}
	defer rows.Close()
	events := make([]*AuditEvent, 0, limit)
	for rows.Next() {
		event, err := scanAudit(rows)
		if err != nil {
			return nil, errors.Wrap(err, "scan audit event")
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func scanAudit(row rowScanner) (*AuditEvent, error) {
	event := &AuditEvent{}
	if err := row.Scan(&event.ID, &event.Ts, &event.ActorKind, &event.ActorID, &event.Interface,
		&event.Action, &event.TargetKind, &event.TargetID, &event.BeforeHash, &event.AfterHash,
		&event.Detail, &event.CorrelationID); err != nil {
		return nil, err
	}
	return event, nil
}
