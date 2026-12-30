// Package jobs implements a small persistent job queue with workers,
// exponential retries and periodic schedules. It runs on any db.DB backend
// and has no external dependencies.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/internal/stamps"
)

// Status is the lifecycle state of a job.
type Status string

const (
	StatusPending Status = "pending"
	StatusRunning Status = "running"
	StatusDone    Status = "done"
	StatusFailed  Status = "failed"
)

// Job is one queued unit of work.
type Job struct {
	ID          int64
	Name        string
	Payload     []byte
	RunAt       time.Time
	Attempts    int
	MaxAttempts int
	Status      Status
	LastError   string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// ErrClaimLost reports that a worker's claim on a running job was taken away
// (its lease expired and the job was requeued or reclaimed), so the result of
// that run was not recorded.
var ErrClaimLost = errors.New("jobs: claim on job lost")

// Handler executes a job payload.
type Handler func(context.Context, []byte) error

// EnqueueOption customises a new job.
type EnqueueOption func(*Job)

// RunAt schedules the job for a future time.
func RunAt(at time.Time) EnqueueOption {
	return func(job *Job) { job.RunAt = at }
}

// MaxAttempts sets how many times a failing job is retried (including the
// first run). Values below 1 are treated as 1.
func MaxAttempts(attempts int) EnqueueOption {
	return func(job *Job) {
		if attempts < 1 {
			attempts = 1
		}
		job.MaxAttempts = attempts
	}
}

// Queue persists jobs in a database table.
type Queue struct {
	DB    db.DB
	Table string

	// Lease is how long a reserved job may run without a heartbeat before
	// Reserve reclaims it for another worker. Zero uses DefaultLease.
	Lease time.Duration
}

// DefaultLease is the default running-job lease. Workers heartbeat every
// third of the lease while a handler is running.
const DefaultLease = 5 * time.Minute

func (q *Queue) lease() time.Duration {
	if q != nil && q.Lease > 0 {
		return q.Lease
	}
	return DefaultLease
}

// NewQueue returns a queue. The table is created by Install.
func NewQueue(database db.DB) *Queue {
	return &Queue{DB: database, Table: "foundry_jobs"}
}

func (q *Queue) table() string {
	if q.Table == "" {
		return "foundry_jobs"
	}
	return q.Table
}

func (q *Queue) scheduleTable() string { return q.table() + "_schedules" }

// Install creates the job and schedule tables. It is safe to call repeatedly.
func (q *Queue) Install(ctx context.Context) error {
	if q == nil || q.DB == nil {
		return errors.New("jobs: Queue needs a DB")
	}
	dialect := q.DB.Dialect()
	table := dialect.QuoteIdent(q.table())
	schedules := dialect.QuoteIdent(q.scheduleTable())
	dialectName := strings.ToLower(dialect.Name())
	idType := "INTEGER PRIMARY KEY AUTOINCREMENT"
	payloadType := "BLOB"
	statusType := "TEXT NOT NULL DEFAULT 'pending'"
	lastErrorType := "TEXT NOT NULL DEFAULT ''"
	lastRunType := "TEXT NOT NULL DEFAULT ''"
	timeType := "TEXT"
	scheduleNameType := "TEXT"
	if dialectName == "postgres" {
		idType = "BIGSERIAL PRIMARY KEY"
		payloadType = "BYTEA"
	}
	if dialectName == "mysql" {
		idType = "BIGINT AUTO_INCREMENT PRIMARY KEY"
		statusType = "VARCHAR(32) NOT NULL DEFAULT 'pending'"
		// MySQL/MariaDB reject literal defaults on TEXT columns and cannot use
		// TEXT columns without a prefix length in indexes/primary keys.
		lastErrorType = "TEXT NOT NULL"
		lastRunType = "TEXT NOT NULL"
		timeType = "VARCHAR(64)"
		scheduleNameType = "VARCHAR(255)"
	}
	statements := []string{
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
			id %s,
			name TEXT NOT NULL,
			payload %s,
			run_at %s NOT NULL,
			attempts INTEGER NOT NULL DEFAULT 0,
			max_attempts INTEGER NOT NULL DEFAULT 1,
			status %s,
			last_error %s,
			created_at %s NOT NULL,
			updated_at %s NOT NULL
		)`, table, idType, payloadType, timeType, statusType, lastErrorType, timeType, timeType),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
			name %s PRIMARY KEY,
			interval_seconds INTEGER NOT NULL,
			payload %s,
			next_run %s NOT NULL,
			last_run %s
		)`, schedules, scheduleNameType, payloadType, timeType, lastRunType),
	}
	for _, statement := range statements {
		if _, err := q.DB.Exec(ctx, statement); err != nil {
			return fmt.Errorf("jobs: install: %w", err)
		}
	}
	index := fmt.Sprintf(`CREATE INDEX %s ON %s (status, run_at)`,
		dialect.QuoteIdent(q.table()+"_due"), table)
	if dialectName != "mysql" {
		index = strings.Replace(index, "CREATE INDEX ", "CREATE INDEX IF NOT EXISTS ", 1)
	}
	if _, err := q.DB.Exec(ctx, index); err != nil {
		if dialectName != "mysql" || !isDuplicateIndexError(err) {
			return fmt.Errorf("jobs: install: %w", err)
		}
	}
	for _, stamp := range []struct{ table, key, column string }{
		{q.table(), "id", "run_at"},
		{q.table(), "id", "created_at"},
		{q.table(), "id", "updated_at"},
		{q.scheduleTable(), "name", "next_run"},
		{q.scheduleTable(), "name", "last_run"},
	} {
		if err := stamps.Widen(ctx, q.DB, stamp.table, stamp.key, stamp.column); err != nil {
			return fmt.Errorf("jobs: install: %w", err)
		}
	}
	return nil
}

func isDuplicateIndexError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "duplicate key name") ||
		strings.Contains(message, "already exists")
}

// Enqueue inserts a pending job and returns its id.
func (q *Queue) Enqueue(ctx context.Context, name string, payload []byte, options ...EnqueueOption) (int64, error) {
	if q == nil || q.DB == nil {
		return 0, errors.New("jobs: Queue needs a DB")
	}
	if strings.TrimSpace(name) == "" {
		return 0, errors.New("jobs: job name is required")
	}
	now := time.Now().UTC()
	job := &Job{
		Name: name, Payload: append([]byte(nil), payload...),
		RunAt: now, MaxAttempts: 1, Status: StatusPending,
		CreatedAt: now, UpdatedAt: now,
	}
	for _, option := range options {
		if option != nil {
			option(job)
		}
	}
	if job.RunAt.IsZero() {
		job.RunAt = now
	}
	if job.MaxAttempts < 1 {
		job.MaxAttempts = 1
	}
	dialect := q.DB.Dialect()
	args := []any{
		job.Name, job.Payload, formatTime(job.RunAt), job.Attempts, job.MaxAttempts,
		string(StatusPending), "", formatTime(job.CreatedAt), formatTime(job.UpdatedAt),
	}
	insert := fmt.Sprintf(`INSERT INTO %s
		(name, payload, run_at, attempts, max_attempts, status, last_error, created_at, updated_at)
		VALUES (%s)`,
		dialect.QuoteIdent(q.table()),
		placeholders(dialect, 1, len(args)))
	if dialect.SupportsReturning() {
		rows, err := q.DB.Query(ctx, insert+" RETURNING id", args...)
		if err != nil {
			return 0, fmt.Errorf("jobs: enqueue: %w", err)
		}
		defer rows.Close()
		if !rows.Next() {
			return 0, errors.New("jobs: enqueue returned no id")
		}
		var id int64
		if err := rows.Scan(&id); err != nil {
			return 0, fmt.Errorf("jobs: enqueue scan: %w", err)
		}
		return id, rows.Err()
	}
	result, err := q.DB.Exec(ctx, insert, args...)
	if err != nil {
		return 0, fmt.Errorf("jobs: enqueue: %w", err)
	}
	return result.LastInsertID, nil
}

// Reserve marks due jobs as running and returns them. It is safe for
// concurrent workers: PostgreSQL uses FOR UPDATE SKIP LOCKED and SQLite uses
// a write transaction.
func (q *Queue) Reserve(ctx context.Context, limit int) ([]Job, error) {
	if q == nil || q.DB == nil {
		return nil, errors.New("jobs: Queue needs a DB")
	}
	if limit < 1 {
		limit = 1
	}
	if _, err := q.RecoverStale(ctx, q.lease()); err != nil {
		return nil, err
	}
	reserve := q.reserveSQLite
	switch strings.ToLower(q.DB.Dialect().Name()) {
	case "postgres":
		reserve = q.reservePostgres
	case "mysql":
		reserve = q.reserveMySQL
	}
	var jobs []Job
	err := retryTransient(ctx, func() (err error) {
		jobs, err = reserve(ctx, limit)
		return err
	})
	return jobs, err
}

func (q *Queue) reserveMySQL(ctx context.Context, limit int) ([]Job, error) {
	dialect := q.DB.Dialect()
	table := dialect.QuoteIdent(q.table())
	tx, err := q.DB.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("jobs: reserve begin: %w", err)
	}
	defer tx.Rollback(ctx)
	now := formatTime(time.Now().UTC())
	selectSQL := fmt.Sprintf(`SELECT id FROM %s WHERE status = %s AND run_at <= %s ORDER BY run_at, id LIMIT %s FOR UPDATE SKIP LOCKED`,
		table, dialect.Placeholder(1), dialect.Placeholder(2), dialect.Placeholder(3))
	rows, err := tx.Query(ctx, selectSQL, string(StatusPending), now, limit)
	if err != nil {
		return nil, fmt.Errorf("jobs: reserve select: %w", err)
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, fmt.Errorf("jobs: reserve scan: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if len(ids) == 0 {
		if err := tx.Commit(ctx); err != nil {
			return nil, err
		}
		return nil, nil
	}
	for _, id := range ids {
		update := fmt.Sprintf(`UPDATE %s SET status = %s, updated_at = %s WHERE id = %s`,
			table, dialect.Placeholder(1), dialect.Placeholder(2), dialect.Placeholder(3))
		if _, err := tx.Exec(ctx, update, string(StatusRunning), now, id); err != nil {
			return nil, fmt.Errorf("jobs: reserve update: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return q.byIDs(ctx, ids)
}

func (q *Queue) reservePostgres(ctx context.Context, limit int) ([]Job, error) {
	dialect := q.DB.Dialect()
	table := dialect.QuoteIdent(q.table())
	now := formatTime(time.Now().UTC())
	statement := fmt.Sprintf(`WITH picked AS (
		SELECT id FROM %s WHERE status = %s AND run_at <= %s
		ORDER BY run_at, id LIMIT %s FOR UPDATE SKIP LOCKED
	) UPDATE %s SET status = %s, updated_at = %s
	WHERE id IN (SELECT id FROM picked)
	RETURNING id, name, payload, run_at, attempts, max_attempts, last_error, created_at, updated_at`,
		table, dialect.Placeholder(1), dialect.Placeholder(2), dialect.Placeholder(3),
		table, dialect.Placeholder(4), dialect.Placeholder(5))
	rows, err := q.DB.Query(ctx, statement,
		string(StatusPending), now, limit, string(StatusRunning), now)
	if err != nil {
		return nil, fmt.Errorf("jobs: reserve: %w", err)
	}
	defer rows.Close()
	return scanJobs(rows)
}

func (q *Queue) reserveSQLite(ctx context.Context, limit int) ([]Job, error) {
	dialect := q.DB.Dialect()
	table := dialect.QuoteIdent(q.table())
	tx, err := q.DB.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("jobs: reserve begin: %w", err)
	}
	defer tx.Rollback(ctx)
	selectSQL := fmt.Sprintf(`SELECT id FROM %s WHERE status = %s AND run_at <= %s ORDER BY run_at, id LIMIT %s`,
		table, dialect.Placeholder(1), dialect.Placeholder(2), dialect.Placeholder(3))
	rows, err := tx.Query(ctx, selectSQL, string(StatusPending), formatTime(time.Now().UTC()), limit)
	if err != nil {
		return nil, fmt.Errorf("jobs: reserve select: %w", err)
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, fmt.Errorf("jobs: reserve scan: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if len(ids) == 0 {
		if err := tx.Commit(ctx); err != nil {
			return nil, err
		}
		return nil, nil
	}
	now := formatTime(time.Now().UTC())
	for _, id := range ids {
		update := fmt.Sprintf(`UPDATE %s SET status = %s, updated_at = %s WHERE id = %s`,
			table, dialect.Placeholder(1), dialect.Placeholder(2), dialect.Placeholder(3))
		if _, err := tx.Exec(ctx, update, string(StatusRunning), now, id); err != nil {
			return nil, fmt.Errorf("jobs: reserve update: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return q.byIDs(ctx, ids)
}

func (q *Queue) byIDs(ctx context.Context, ids []int64) ([]Job, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	dialect := q.DB.Dialect()
	table := dialect.QuoteIdent(q.table())
	args := make([]any, len(ids))
	marks := make([]string, len(ids))
	for i, id := range ids {
		args[i] = id
		marks[i] = dialect.Placeholder(i + 1)
	}
	statement := fmt.Sprintf(`SELECT id, name, payload, run_at, attempts, max_attempts, last_error, created_at, updated_at
		FROM %s WHERE id IN (%s) ORDER BY run_at, id`, table, strings.Join(marks, ", "))
	rows, err := q.DB.Query(ctx, statement, args...)
	if err != nil {
		return nil, fmt.Errorf("jobs: load reserved: %w", err)
	}
	defer rows.Close()
	return scanJobs(rows)
}

// RecoverStale requeues running jobs whose lease expired. Each reclaimed job
// consumes an attempt; jobs without attempts left become failed. It returns
// the number of reclaimed jobs. A lease <= 0 uses DefaultLease.
func (q *Queue) RecoverStale(ctx context.Context, lease time.Duration) (int, error) {
	if q == nil || q.DB == nil {
		return 0, errors.New("jobs: Queue needs a DB")
	}
	if lease <= 0 {
		lease = DefaultLease
	}
	cutoff := formatTime(time.Now().UTC().Add(-lease))
	dialect := q.DB.Dialect()
	statement := fmt.Sprintf(`SELECT id FROM %s WHERE status = %s AND updated_at < %s`,
		dialect.QuoteIdent(q.table()), dialect.Placeholder(1), dialect.Placeholder(2))
	rows, err := q.DB.Query(ctx, statement, string(StatusRunning), cutoff)
	if err != nil {
		return 0, fmt.Errorf("jobs: recover stale: %w", err)
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, fmt.Errorf("jobs: recover stale scan: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	recovered := 0
	for _, id := range ids {
		job, err := q.Get(ctx, id)
		if err != nil {
			return recovered, err
		}
		if job.Status != StatusRunning {
			continue
		}
		// The guard rejects the update when another process recovered the job
		// or its worker sent a heartbeat since the SELECT above.
		ok, err := q.recordFailure(ctx, job, errors.New("jobs: worker lease expired"), time.Now().UTC(),
			guard{statuses: []Status{StatusRunning}, attempts: &job.Attempts, staleBefore: cutoff})
		if err != nil {
			return recovered, err
		}
		if ok {
			recovered++
		}
	}
	return recovered, nil
}

// Heartbeat extends the lease of a running job.
func (q *Queue) Heartbeat(ctx context.Context, id int64) error {
	if q == nil || q.DB == nil {
		return errors.New("jobs: Queue needs a DB")
	}
	return q.heartbeat(ctx, id, nil)
}

// heartbeat extends the lease; a non-nil attempts limits it to that claim.
func (q *Queue) heartbeat(ctx context.Context, id int64, attempts *int) error {
	dialect := q.DB.Dialect()
	statement := fmt.Sprintf(`UPDATE %s SET updated_at = %s WHERE id = %s AND status = %s`,
		dialect.QuoteIdent(q.table()), dialect.Placeholder(1), dialect.Placeholder(2), dialect.Placeholder(3))
	args := []any{formatTime(time.Now().UTC()), id, string(StatusRunning)}
	if attempts != nil {
		statement += " AND attempts = " + dialect.Placeholder(4)
		args = append(args, *attempts)
	}
	if _, err := q.DB.Exec(ctx, statement, args...); err != nil {
		return fmt.Errorf("jobs: heartbeat: %w", err)
	}
	return nil
}

// Complete marks a job as done. A job that already finished (done or failed)
// is left unchanged.
func (q *Queue) Complete(ctx context.Context, id int64) error {
	_, err := q.updateStatus(ctx, id, StatusDone, "", time.Time{}, guard{statuses: unfinished})
	return err
}

// Fail records an error. When attempts remain, the job returns to pending with
// the supplied retry time; otherwise it becomes failed. A job that already
// finished (done or failed) is left unchanged.
func (q *Queue) Fail(ctx context.Context, id int64, jobErr error, retryAt time.Time) error {
	for {
		job, err := q.Get(ctx, id)
		if err != nil {
			return err
		}
		if job.Status == StatusDone || job.Status == StatusFailed {
			return nil
		}
		ok, err := q.recordFailure(ctx, job, jobErr, retryAt,
			guard{statuses: unfinished, attempts: &job.Attempts})
		if err != nil || ok {
			return err
		}
		// Another failure was recorded concurrently; count this one on top.
	}
}

// recordFailure consumes one attempt of job if the guard still matches.
func (q *Queue) recordFailure(ctx context.Context, job Job, jobErr error, retryAt time.Time, when guard) (bool, error) {
	message := ""
	if jobErr != nil {
		message = jobErr.Error()
	}
	attempts := job.Attempts + 1
	if attempts < job.MaxAttempts {
		return q.updateStatus(ctx, job.ID, StatusPending, message, retryAt, when, attempts)
	}
	return q.updateStatus(ctx, job.ID, StatusFailed, message, time.Time{}, when, attempts)
}

// Get loads one job.
func (q *Queue) Get(ctx context.Context, id int64) (Job, error) {
	dialect := q.DB.Dialect()
	statement := fmt.Sprintf(`SELECT id, name, payload, run_at, attempts, max_attempts, status, last_error, created_at, updated_at
		FROM %s WHERE id = %s`, dialect.QuoteIdent(q.table()), dialect.Placeholder(1))
	rows, err := q.DB.Query(ctx, statement, id)
	if err != nil {
		return Job{}, fmt.Errorf("jobs: get: %w", err)
	}
	defer rows.Close()
	jobs, err := scanJobsIncludingStatus(rows)
	if err != nil {
		return Job{}, err
	}
	if len(jobs) == 0 {
		return Job{}, fmt.Errorf("jobs: job %d not found", id)
	}
	return jobs[0], nil
}

// guard restricts a status update to rows still in the expected state.
type guard struct {
	statuses    []Status
	attempts    *int
	staleBefore string
}

var unfinished = []Status{StatusPending, StatusRunning}

// claim matches the run started by a Reserve that returned this attempt count.
// Every way of losing a running job consumes an attempt, so the pair is unique.
func claim(attempts int) guard {
	return guard{statuses: []Status{StatusRunning}, attempts: &attempts}
}

// updateStatus reports whether a row matching the guard was updated.
func (q *Queue) updateStatus(ctx context.Context, id int64, status Status, message string, runAt time.Time, when guard, attempts ...int) (bool, error) {
	dialect := q.DB.Dialect()
	var args []any
	bind := func(value any) string {
		args = append(args, value)
		return dialect.Placeholder(len(args))
	}
	sets := []string{
		"status = " + bind(string(status)),
		"last_error = " + bind(message),
		"updated_at = " + bind(formatTime(time.Now().UTC())),
	}
	if !runAt.IsZero() {
		sets = append(sets, "run_at = "+bind(formatTime(runAt)))
	}
	if len(attempts) > 0 {
		sets = append(sets, "attempts = "+bind(attempts[0]))
	}
	where := []string{"id = " + bind(id)}
	if len(when.statuses) > 0 {
		marks := make([]string, len(when.statuses))
		for i, allowed := range when.statuses {
			marks[i] = bind(string(allowed))
		}
		where = append(where, "status IN ("+strings.Join(marks, ", ")+")")
	}
	if when.attempts != nil {
		where = append(where, "attempts = "+bind(*when.attempts))
	}
	if when.staleBefore != "" {
		where = append(where, "updated_at < "+bind(when.staleBefore))
	}
	statement := fmt.Sprintf(`UPDATE %s SET %s WHERE %s`,
		dialect.QuoteIdent(q.table()), strings.Join(sets, ", "), strings.Join(where, " AND "))
	var result db.Result
	err := retryTransient(ctx, func() (err error) {
		result, err = q.DB.Exec(ctx, statement, args...)
		return err
	})
	if err != nil {
		return false, fmt.Errorf("jobs: update status: %w", err)
	}
	return result.RowsAffected > 0, nil
}

// AddSchedule creates or replaces a periodic schedule.
func (q *Queue) AddSchedule(ctx context.Context, name string, interval time.Duration, payload []byte, startAt time.Time) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("jobs: schedule name is required")
	}
	if interval < time.Second {
		return errors.New("jobs: schedule interval must be at least one second")
	}
	if startAt.IsZero() {
		startAt = time.Now().UTC()
	}
	dialect := q.DB.Dialect()
	table := dialect.QuoteIdent(q.scheduleTable())
	if _, err := q.DB.Exec(ctx,
		fmt.Sprintf(`DELETE FROM %s WHERE name = %s`, table, dialect.Placeholder(1)), name); err != nil {
		return fmt.Errorf("jobs: replace schedule: %w", err)
	}
	insert := fmt.Sprintf(`INSERT INTO %s (name, interval_seconds, payload, next_run, last_run) VALUES (%s)`,
		table, placeholders(dialect, 1, 5))
	_, err := q.DB.Exec(ctx, insert, name, int64(interval/time.Second), payload, formatTime(startAt), "")
	if err != nil {
		return fmt.Errorf("jobs: add schedule: %w", err)
	}
	return nil
}

// Scheduler enqueues jobs for due schedules.
type Scheduler struct {
	Queue        *Queue
	PollInterval time.Duration
}

// RunOnce enqueues every due schedule and returns how many fired.
func (s *Scheduler) RunOnce(ctx context.Context) (int, error) {
	if s == nil || s.Queue == nil {
		return 0, errors.New("jobs: Scheduler needs a Queue")
	}
	dialect := s.Queue.DB.Dialect()
	table := dialect.QuoteIdent(s.Queue.scheduleTable())
	now := time.Now().UTC()
	statement := fmt.Sprintf(`SELECT name, interval_seconds, payload, next_run FROM %s WHERE next_run <= %s ORDER BY next_run`,
		table, dialect.Placeholder(1))
	rows, err := s.Queue.DB.Query(ctx, statement, formatTime(now))
	if err != nil {
		return 0, fmt.Errorf("jobs: schedules: %w", err)
	}
	type schedule struct {
		name     string
		interval int64
		payload  []byte
		next     time.Time
		rawNext  string
	}
	var due []schedule
	for rows.Next() {
		var item schedule
		if err := rows.Scan(&item.name, &item.interval, &item.payload, &item.rawNext); err != nil {
			rows.Close()
			return 0, err
		}
		item.next, _ = parseTime(item.rawNext)
		due = append(due, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	fired := 0
	for _, item := range due {
		next := now.Add(time.Duration(item.interval) * time.Second)
		// Compare-and-swap on next_run so two scheduler instances cannot fire
		// the same occurrence twice.
		update := fmt.Sprintf(`UPDATE %s SET next_run = %s, last_run = %s WHERE name = %s AND next_run = %s`,
			table, dialect.Placeholder(1), dialect.Placeholder(2), dialect.Placeholder(3), dialect.Placeholder(4))
		result, err := s.Queue.DB.Exec(ctx, update, formatTime(next), formatTime(now), item.name, item.rawNext)
		if err != nil {
			return fired, err
		}
		if result.RowsAffected == 0 {
			continue
		}
		if _, err := s.Queue.Enqueue(ctx, item.name, item.payload); err != nil {
			// Best effort restore so the occurrence can be retried.
			restore := fmt.Sprintf(`UPDATE %s SET next_run = %s WHERE name = %s`,
				table, dialect.Placeholder(1), dialect.Placeholder(2))
			_, _ = s.Queue.DB.Exec(ctx, restore, item.rawNext, item.name)
			return fired, err
		}
		fired++
	}
	return fired, nil
}

func placeholders(dialect db.Dialect, start, count int) string {
	marks := make([]string, count)
	for i := 0; i < count; i++ {
		marks[i] = dialect.Placeholder(start + i)
	}
	return strings.Join(marks, ", ")
}

const timeLayout = stamps.Layout

func formatTime(t time.Time) string { return t.UTC().Format(timeLayout) }

func parseTime(raw string) (time.Time, error) {
	if raw == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339Nano, raw)
}

func scanJobs(rows db.Rows) ([]Job, error) {
	return scanJobsWithStatus(rows)
}

func scanJobsIncludingStatus(rows db.Rows) ([]Job, error) {
	var out []Job
	for rows.Next() {
		var job Job
		var payload []byte
		var runAt, createdAt, updatedAt, status string
		if err := rows.Scan(&job.ID, &job.Name, &payload, &runAt, &job.Attempts, &job.MaxAttempts,
			&status, &job.LastError, &createdAt, &updatedAt); err != nil {
			return nil, fmt.Errorf("jobs: scan: %w", err)
		}
		job.Payload = append([]byte(nil), payload...)
		job.RunAt, _ = parseTime(runAt)
		job.CreatedAt, _ = parseTime(createdAt)
		job.UpdatedAt, _ = parseTime(updatedAt)
		job.Status = Status(status)
		out = append(out, job)
	}
	return out, rows.Err()
}

func scanJobsWithStatus(rows db.Rows) ([]Job, error) {
	var out []Job
	for rows.Next() {
		var job Job
		var payload []byte
		var runAt, createdAt, updatedAt string
		if err := rows.Scan(&job.ID, &job.Name, &payload, &runAt, &job.Attempts, &job.MaxAttempts,
			&job.LastError, &createdAt, &updatedAt); err != nil {
			return nil, fmt.Errorf("jobs: scan: %w", err)
		}
		job.Payload = append([]byte(nil), payload...)
		job.RunAt, _ = parseTime(runAt)
		job.CreatedAt, _ = parseTime(createdAt)
		job.UpdatedAt, _ = parseTime(updatedAt)
		job.Status = StatusRunning
		out = append(out, job)
	}
	return out, rows.Err()
}
