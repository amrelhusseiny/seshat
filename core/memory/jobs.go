package memory

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/pkg/errors"
)

// Enqueue adds a job. When a job of the same kind already waits for the same
// source, that job is superseded first, so a source edited five times while a
// worker is busy leaves one runnable job rather than five.
func (d *Database) Enqueue(ctx context.Context, request EnqueueJob) (*Job, error) {
	if !request.Kind.Valid() {
		return nil, errors.Errorf("invalid job kind %q", request.Kind)
	}
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "begin enqueue job")
	}
	defer func() { _ = tx.Rollback() }()

	now := d.now().Unix()
	if request.SourceID != nil {
		if err := supersedeSupersededByVersion(ctx, tx, now, *request.SourceID, request.Kind, request.SourceVersion); err != nil {
			return nil, err
		}
	}
	job, err := d.enqueueJobTx(ctx, tx, now, request)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "commit enqueue job")
	}
	return job, nil
}

// enqueueJobTx inserts a job and supersedes older queued or retrying jobs for
// the same source and kind. Running jobs are left alone: their worker will find
// the version stale and mark itself superseded.
func (d *Database) enqueueJobTx(ctx context.Context, tx *sql.Tx, now int64, request EnqueueJob) (*Job, error) {
	if request.SourceID != nil {
		if _, err := tx.ExecContext(ctx, `
UPDATE job SET state = 'SUPERSEDED', updated_ts = ?
WHERE source_id = ? AND kind = ? AND state IN ('QUEUED', 'RETRY_WAIT')`,
			now, *request.SourceID, request.Kind); err != nil {
			return nil, errors.Wrap(err, "supersede queued jobs")
		}
	}
	uid := newJobUID()
	payload := request.Payload
	if payload == "" {
		payload = "{}"
	}
	result, err := tx.ExecContext(ctx, `
INSERT INTO job (uid, kind, source_id, source_version, state, attempts, next_run_ts,
  error_code, error_message, correlation_id, payload, created_ts, updated_ts)
VALUES (?, ?, ?, ?, 'QUEUED', 0, ?, '', '', ?, ?, ?, ?)`,
		uid, request.Kind, nullableInt64(request.SourceID), request.SourceVersion, now,
		request.CorrelationID, payload, now, now)
	if err != nil {
		return nil, errors.Wrap(err, "insert job")
	}
	id, err := result.LastInsertId()
	if err != nil {
		return nil, errors.Wrap(err, "insert job id")
	}
	return d.getJobTx(ctx, tx, id)
}

// supersedeSupersededByVersion marks queued jobs of the same kind whose source
// version differs from the one being enqueued. This is the database half of
// obsolete-job suppression; the worker repeats the check before dispatch.
func supersedeSupersededByVersion(ctx context.Context, tx *sql.Tx, now int64, sourceID int64, kind JobKind, currentVersion string) error {
	if currentVersion == "" {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE job SET state = 'SUPERSEDED', updated_ts = ?
WHERE source_id = ? AND kind = ? AND state IN ('QUEUED', 'RETRY_WAIT') AND source_version <> ?`,
		now, sourceID, kind, currentVersion); err != nil {
		return errors.Wrap(err, "supersede outdated queued jobs")
	}
	return nil
}

func supersedeJobsTx(ctx context.Context, tx *sql.Tx, sourceID int64, now int64) error {
	if _, err := tx.ExecContext(ctx, `
UPDATE job SET state = 'SUPERSEDED', updated_ts = ?
WHERE source_id = ? AND state IN ('QUEUED', 'RETRY_WAIT')`, now, sourceID); err != nil {
		return errors.Wrap(err, "supersede jobs of source")
	}
	return nil
}

func nullableInt64(value *int64) any {
	if value == nil {
		return nil
	}
	return *value
}

func (d *Database) getJobTx(ctx context.Context, tx *sql.Tx, id int64) (*Job, error) {
	row := tx.QueryRowContext(ctx, jobSelect+` WHERE id = ?`, id)
	return scanJob(row)
}

const jobSelect = `
SELECT id, uid, kind, source_id, source_version, state, attempts, next_run_ts,
  error_code, error_message, correlation_id, payload, created_ts, updated_ts
FROM job`

// GetJob returns one job by id.
func (d *Database) GetJob(ctx context.Context, id int64) (*Job, error) {
	row := d.db.QueryRowContext(ctx, jobSelect+` WHERE id = ?`, id)
	job, err := scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.Wrapf(err, "get job %d", id)
	}
	return job, nil
}

// ClaimNextJob atomically claims the next runnable job. The claim is a single
// UPDATE ... RETURNING under SQLite's write lock, so two workers can never take
// the same row.
func (d *Database) ClaimNextJob(ctx context.Context, kinds []JobKind, now time.Time) (*Job, error) {
	if len(kinds) == 0 {
		return nil, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(kinds)), ",")
	args := make([]any, 0, len(kinds)+2)
	for _, kind := range kinds {
		args = append(args, kind)
	}
	args = append(args, now.Unix(), now.Unix())
	row := d.db.QueryRowContext(ctx, `
UPDATE job SET state = 'RUNNING', attempts = attempts + 1, updated_ts = ?
WHERE id = (
  SELECT id FROM job
  WHERE kind IN (`+placeholders+`) AND state IN ('QUEUED', 'RETRY_WAIT') AND next_run_ts <= ?
  ORDER BY next_run_ts, id LIMIT 1
)
RETURNING id, uid, kind, source_id, source_version, state, attempts, next_run_ts,
  error_code, error_message, correlation_id, payload, created_ts, updated_ts`,
		append([]any{now.Unix()}, args...)...)
	job, err := scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.Wrap(err, "claim next job")
	}
	return job, nil
}

// JobOutcome is the result a worker reports for a claimed job.
type JobOutcome struct {
	State      JobState
	ErrorCode  string
	ErrorText  string
	RetryAfter time.Duration
}

// CompleteJob records the outcome. A retry is rescheduled with a delay; every
// other state is terminal. The error text must already be safe to display:
// the gateway scrubs provider messages before they reach this call.
func (d *Database) CompleteJob(ctx context.Context, id int64, outcome JobOutcome) error {
	now := d.now()
	nextRun := now.Unix()
	if outcome.State == JobStateRetryWait {
		if outcome.RetryAfter <= 0 {
			outcome.RetryAfter = 30 * time.Second
		}
		nextRun = now.Add(outcome.RetryAfter).Unix()
	}
	result, err := d.db.ExecContext(ctx, `
UPDATE job SET state = ?, error_code = ?, error_message = ?, next_run_ts = ?, updated_ts = ?
WHERE id = ?`, outcome.State, outcome.ErrorCode, outcome.ErrorText, nextRun, now.Unix(), id)
	if err != nil {
		return errors.Wrapf(err, "complete job %d", id)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return errors.Wrap(err, "complete job rows")
	}
	if affected == 0 {
		return errors.Errorf("job %d does not exist", id)
	}
	return nil
}

// SourceVersionIsCurrent reports whether a job's source version is still the
// one the source points at. Workers call it immediately before dispatch: a
// stale version is cancelled without spending a provider request.
func (d *Database) SourceVersionIsCurrent(ctx context.Context, sourceID int64, sourceVersion string) (bool, error) {
	var observed string
	err := d.db.QueryRowContext(ctx, `SELECT observed_version FROM source WHERE id = ?`, sourceID).Scan(&observed)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, errors.Wrapf(err, "read source version of %d", sourceID)
	}
	return strings.HasSuffix(sourceVersion, observed) || strings.HasPrefix(sourceVersion, observed+":"), nil
}

// FindJobs selects jobs for the Processing view and for tests.
type FindJobs struct {
	Kind   *JobKind
	State  *JobState
	Limit  *int
	Offset *int
}

// ListJobs returns jobs newest first.
func (d *Database) ListJobs(ctx context.Context, find FindJobs) ([]*Job, error) {
	query := jobSelect
	clauses := make([]string, 0, 2)
	args := make([]any, 0, 3)
	if find.Kind != nil {
		clauses = append(clauses, "kind = ?")
		args = append(args, *find.Kind)
	}
	if find.State != nil {
		clauses = append(clauses, "state = ?")
		args = append(args, *find.State)
	}
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	query += " ORDER BY id DESC"
	if find.Limit != nil {
		query += " LIMIT ?"
		args = append(args, *find.Limit)
	}
	if find.Offset != nil {
		query += " OFFSET ?"
		args = append(args, *find.Offset)
	}
	rows, err := d.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrap(err, "list jobs")
	}
	defer rows.Close()
	jobs := make([]*Job, 0, 16)
	for rows.Next() {
		job, err := scanJob(rows)
		if err != nil {
			return nil, errors.Wrap(err, "scan job")
		}
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}

// RetryJob returns a terminal job to the queue. The user asked for it, so the
// attempt counter is not reset: repeated manual retries stay visible.
func (d *Database) RetryJob(ctx context.Context, id int64) (*Job, error) {
	now := d.now().Unix()
	result, err := d.db.ExecContext(ctx, `
UPDATE job SET state = 'QUEUED', next_run_ts = ?, error_code = '', error_message = '', updated_ts = ?
WHERE id = ? AND state IN ('FAILED', 'CANCELLED')`, now, now, id)
	if err != nil {
		return nil, errors.Wrapf(err, "retry job %d", id)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, errors.Wrap(err, "retry job rows")
	}
	if affected == 0 {
		return nil, errors.Errorf("job %d is not retryable", id)
	}
	return d.GetJob(ctx, id)
}

// CancelJobsForSource cancels everything queued for a source, used when the
// source is excluded or deleted.
func (d *Database) CancelJobsForSource(ctx context.Context, sourceID int64) error {
	if _, err := d.db.ExecContext(ctx, `
UPDATE job SET state = 'CANCELLED', updated_ts = ?
WHERE source_id = ? AND state IN ('QUEUED', 'RETRY_WAIT')`, d.now().Unix(), sourceID); err != nil {
		return errors.Wrapf(err, "cancel jobs of source %d", sourceID)
	}
	return nil
}

func scanJob(row rowScanner) (*Job, error) {
	job := &Job{}
	var kind, state string
	var sourceID sql.NullInt64
	if err := row.Scan(&job.ID, &job.UID, &kind, &sourceID, &job.SourceVersion, &state,
		&job.Attempts, &job.NextRunTs, &job.ErrorCode, &job.ErrorMessage,
		&job.CorrelationID, &job.Payload, &job.CreatedTs, &job.UpdatedTs); err != nil {
		return nil, err
	}
	job.Kind = JobKind(kind)
	job.State = JobState(state)
	if sourceID.Valid {
		id := sourceID.Int64
		job.SourceID = &id
	}
	return job, nil
}

// Valid reports whether the kind is recognized.
func (k JobKind) Valid() bool {
	switch k {
	case JobKindEmbed, JobKindExtract, JobKindDream, JobKindReindex:
		return true
	default:
		return false
	}
}

// GetJobByUID returns one job by uid, or nil when it does not exist.
func (d *Database) GetJobByUID(ctx context.Context, uid string) (*Job, error) {
	row := d.db.QueryRowContext(ctx, jobSelect+` WHERE uid = ?`, uid)
	job, err := scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.Wrapf(err, "get job %s", uid)
	}
	return job, nil
}

// RequeueRunningJobs returns jobs left RUNNING by a previous process to the
// queue. A process that died mid-job must not strand work: the worker re-checks
// the source version before spending a request, so requeueing is always safe.
func (d *Database) RequeueRunningJobs(ctx context.Context) (int64, error) {
	result, err := d.db.ExecContext(ctx, `
UPDATE job SET state = 'QUEUED', next_run_ts = ?, updated_ts = ?
WHERE state = 'RUNNING'`, d.now().Unix(), d.now().Unix())
	if err != nil {
		return 0, errors.Wrap(err, "requeue running jobs")
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, errors.Wrap(err, "requeue running job rows")
	}
	return affected, nil
}
