package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Job states. The column is unconstrained text on purpose (migration 0001), so the vocabulary lives here.
const (
	JobQueued  = "queued"
	JobRunning = "running"
	JobDone    = "done"
	JobFailed  = "failed"
)

// Job is one narrate request: a document, or one chapter of it, in one voice.
type Job struct {
	ID         string
	DocID      string
	State      string
	SpecJSON   string
	Attempts   int
	LastError  string
	Total      int
	Done       int
	CreatedAt  time.Time
	FinishedAt time.Time
	NotBefore  time.Time
}

const jobColumns = `id, doc_id, state, spec_json, attempts, last_error, total, done, created_at, finished_at, not_before`

func scanJob(row interface{ Scan(...any) error }) (Job, error) {
	var j Job
	var created string
	var finished, notBefore sql.NullString
	if err := row.Scan(&j.ID, &j.DocID, &j.State, &j.SpecJSON, &j.Attempts, &j.LastError, &j.Total, &j.Done,
		&created, &finished, &notBefore); err != nil {
		return Job{}, err
	}
	j.CreatedAt = parseStamp(created)
	if finished.Valid {
		j.FinishedAt = parseStamp(finished.String)
	}
	if notBefore.Valid {
		j.NotBefore = parseStamp(notBefore.String)
	}
	return j, nil
}

// EnqueueJob queues a narration, or returns the one already waiting or running for the same document and
// spec with created false. Asking twice for the same thing costs nothing and starts nothing (D11).
func (s *Store) EnqueueJob(ctx context.Context, id, docID, specJSON string, total int, now time.Time) (Job, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Job{}, false, fmt.Errorf("begin enqueue: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	row := tx.QueryRowContext(ctx,
		`SELECT `+jobColumns+` FROM jobs WHERE doc_id = ? AND spec_json = ? AND state IN (?, ?) LIMIT 1`,
		docID, specJSON, JobQueued, JobRunning)
	switch existing, err := scanJob(row); {
	case err == nil:
		return existing, false, nil
	case !errors.Is(err, sql.ErrNoRows):
		return Job{}, false, fmt.Errorf("look up active job: %w", err)
	}

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO jobs (id, doc_id, state, spec_json, total, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		id, docID, JobQueued, specJSON, total, Stamp(now)); err != nil {
		return Job{}, false, fmt.Errorf("insert job: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Job{}, false, fmt.Errorf("commit job: %w", err)
	}
	return Job{ID: id, DocID: docID, State: JobQueued, SpecJSON: specJSON, Total: total, CreatedAt: now}, true, nil
}

// ClaimJob takes the oldest queued job that is due, marks it running and returns it, in one statement, so
// two workers cannot take the same one. ok is false when nothing is due.
func (s *Store) ClaimJob(ctx context.Context, now time.Time) (job Job, ok bool, err error) {
	row := s.db.QueryRowContext(ctx,
		`UPDATE jobs SET state = ?, attempts = attempts + 1, claimed_at = ?
		 WHERE id = (SELECT id FROM jobs WHERE state = ? AND (not_before IS NULL OR not_before <= ?)
		             ORDER BY created_at, id LIMIT 1)
		 RETURNING `+jobColumns,
		JobRunning, Stamp(now), JobQueued, Stamp(now))
	job, err = scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, false, nil
	}
	if err != nil {
		return Job{}, false, fmt.Errorf("claim job: %w", err)
	}
	return job, true, nil
}

// SetJobProgress records how far a running job has got.
func (s *Store) SetJobProgress(ctx context.Context, id string, done, total int) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE jobs SET done = ?, total = ? WHERE id = ?`, done, total, id); err != nil {
		return fmt.Errorf("record progress of job %s: %w", id, err)
	}
	return nil
}

// FinishJob marks a job done.
func (s *Store) FinishJob(ctx context.Context, id string, now time.Time) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE jobs SET state = ?, last_error = '', finished_at = ?, not_before = NULL WHERE id = ?`,
		JobDone, Stamp(now), id); err != nil {
		return fmt.Errorf("finish job %s: %w", id, err)
	}
	return nil
}

// FailJob records why a run did not finish. With a zero retryAt the job is failed for good: the request was
// refused, and running it again would be refused again. Otherwise it goes back to the queue, due at retryAt,
// because the voice boxes being asleep is not the request's fault.
func (s *Store) FailJob(ctx context.Context, id, reason string, retryAt, now time.Time) error {
	var err error
	if retryAt.IsZero() {
		_, err = s.db.ExecContext(ctx,
			`UPDATE jobs SET state = ?, last_error = ?, finished_at = ? WHERE id = ?`,
			JobFailed, reason, Stamp(now), id)
	} else {
		_, err = s.db.ExecContext(ctx,
			`UPDATE jobs SET state = ?, last_error = ?, not_before = ? WHERE id = ?`,
			JobQueued, reason, Stamp(retryAt), id)
	}
	if err != nil {
		return fmt.Errorf("record failure of job %s: %w", id, err)
	}
	return nil
}

// RequeueRunning puts every job a previous process left running back in the queue and returns how many. It
// runs once, at start, before any worker does: a job that was running when the process died is not running
// now, and the sentences it finished are already in the vault, so running it again loses nothing.
func (s *Store) RequeueRunning(ctx context.Context) (int, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE jobs SET state = ?, not_before = NULL WHERE state = ?`, JobQueued, JobRunning)
	if err != nil {
		return 0, fmt.Errorf("requeue interrupted jobs: %w", err)
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// Job returns one job.
func (s *Store) Job(ctx context.Context, id string) (Job, error) {
	j, err := scanJob(s.db.QueryRowContext(ctx, `SELECT `+jobColumns+` FROM jobs WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, ErrNotFound
	}
	if err != nil {
		return Job{}, fmt.Errorf("read job %s: %w", id, err)
	}
	return j, nil
}

// JobsForDocument lists a document's jobs, newest first.
func (s *Store) JobsForDocument(ctx context.Context, docID string) ([]Job, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+jobColumns+` FROM jobs WHERE doc_id = ? ORDER BY created_at DESC, id`, docID)
	if err != nil {
		return nil, fmt.Errorf("list jobs of %s: %w", docID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, fmt.Errorf("read job row: %w", err)
		}
		out = append(out, j)
	}
	return out, rows.Err()
}
