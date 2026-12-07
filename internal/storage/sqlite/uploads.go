package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"publishermcp/internal/domain"
)

// CreateUploadSession stores an open session with its declared files.
func (d *DB) CreateUploadSession(ctx context.Context, s domain.UploadSession, tokenHash [32]byte) error {
	return d.WithTx(ctx, func(tx Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO upload_session
			(id, project_id, upload_token_hash, state, created_at, expires_at) VALUES (?, ?, ?, 'open', ?, ?)`,
			s.ID, s.ProjectID, tokenHash[:], ms(s.CreatedAt), ms(s.ExpiresAt)); err != nil {
			return fmt.Errorf("insert upload session: %w", err)
		}
		for i, f := range s.Files {
			if _, err := tx.ExecContext(ctx, `INSERT INTO staged_file
				(session_id, name, role, content_type, declared_size, declared_sha256, ordinal) VALUES (?, ?, ?, ?, ?, ?, ?)`,
				s.ID, f.Name, string(f.Role), f.ContentType, f.Size, f.SHA256[:], i); err != nil {
				return fmt.Errorf("insert staged file: %w", err)
			}
		}
		return nil
	})
}

// UploadSession returns a session with its staged files and the hash of its upload token.
func (d *DB) UploadSession(ctx context.Context, id string) (domain.UploadSession, [32]byte, bool, error) {
	s, hash, err := uploadSession(ctx, d.reader, id)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.UploadSession{}, hash, false, nil
	}
	return s, hash, err == nil, err
}

func uploadSession(ctx context.Context, q querier, id string) (domain.UploadSession, [32]byte, error) {
	var (
		s                domain.UploadSession
		hash             []byte
		created, expires int64
	)
	err := q.QueryRowContext(ctx, `SELECT s.id, s.project_id, p.name, s.state, s.created_at, s.expires_at, s.upload_token_hash
		FROM upload_session s JOIN project p ON p.id = s.project_id WHERE s.id = ?`, id).Scan(
		&s.ID, &s.ProjectID, &s.Project, &s.State, &created, &expires, &hash)
	if err != nil {
		return s, [32]byte{}, err
	}
	s.CreatedAt, s.ExpiresAt = fromMS(created), fromMS(expires)
	rows, err := q.QueryContext(ctx, `SELECT name, role, content_type, declared_size, declared_sha256, sha256 IS NOT NULL
		FROM staged_file WHERE session_id = ? ORDER BY ordinal`, id)
	if err != nil {
		return s, [32]byte{}, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			f    domain.StagedFile
			role string
			sum  []byte
		)
		if err := rows.Scan(&f.Name, &role, &f.ContentType, &f.Size, &sum, &f.Uploaded); err != nil {
			return s, [32]byte{}, err
		}
		f.Role, f.SHA256 = domain.FileRole(role), toHash(sum)
		s.Files = append(s.Files, f)
	}
	return s, toHash(hash), rows.Err()
}

// requireOpen loads a session for update and checks that it is open and not expired.
func requireOpen(ctx context.Context, tx Tx, id string, now time.Time) (domain.UploadSession, error) {
	s, _, err := uploadSession(ctx, tx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return s, domain.NotFound("Upload session " + id + " does not exist.")
	}
	if err != nil {
		return s, err
	}
	switch {
	case s.State == domain.SessionOpen && !now.Before(s.ExpiresAt):
		return s, domain.Conflict(domain.ProblemUploadExpired,
			"Upload session "+id+" expired at "+s.ExpiresAt.Format(time.RFC3339)+". Call publish_prepare again.")
	case s.State == domain.SessionExpired:
		return s, domain.Conflict(domain.ProblemUploadExpired, "Upload session "+id+" has expired. Call publish_prepare again.")
	case s.State != domain.SessionOpen:
		return s, domain.Conflict(domain.ProblemConflict, "Upload session "+id+" is already "+s.State+".")
	}
	return s, nil
}

// MarkStagedUploaded records that a staged file's bytes are stored in the blob store under sum.
func (d *DB) MarkStagedUploaded(ctx context.Context, sessionID, name string, sum [32]byte, size int64, now time.Time) error {
	return d.WithTx(ctx, func(tx Tx) error {
		if _, err := requireOpen(ctx, tx, sessionID, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO blob (sha256, size, created_at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING",
			sum[:], size, ms(now)); err != nil {
			return fmt.Errorf("insert blob: %w", err)
		}
		res, err := tx.ExecContext(ctx, "UPDATE staged_file SET sha256 = ? WHERE session_id = ? AND name = ?", sum[:], sessionID, name)
		if err != nil {
			return fmt.Errorf("update staged file: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return domain.NotFound("File " + name + " was not declared in upload session " + sessionID + ".")
		}
		return nil
	})
}

// AbortUploadSession marks an open session aborted. Aborting twice is a no-op.
func (d *DB) AbortUploadSession(ctx context.Context, id string, now time.Time) error {
	return d.WithTx(ctx, func(tx Tx) error {
		s, err := requireOpen(ctx, tx, id, now)
		if s.State == domain.SessionAborted {
			return nil
		}
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE upload_session SET state = 'aborted' WHERE id = ?", id)
		return err
	})
}

// ExpireUploadSessions marks open sessions past their expiry as expired and deletes finished
// sessions (and their staged files, which releases blob references) older than retain.
func (d *DB) ExpireUploadSessions(ctx context.Context, now time.Time, retain time.Duration) (expired, deleted int64, err error) {
	err = d.WithTx(ctx, func(tx Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE upload_session SET state = 'expired' WHERE state = 'open' AND expires_at <= ?", ms(now))
		if err != nil {
			return err
		}
		expired, _ = res.RowsAffected()
		res, err = tx.ExecContext(ctx, "DELETE FROM upload_session WHERE state <> 'open' AND expires_at <= ?", ms(now.Add(-retain)))
		if err != nil {
			return err
		}
		deleted, _ = res.RowsAffected()
		return nil
	})
	return expired, deleted, err
}

// CommitPublish is the input of CommitPublish.
type CommitPublish struct {
	SessionID   string
	Version     domain.Version
	Changelog   domain.Changelog
	Rendered    domain.Rendered
	PublishedBy string
	Now         time.Time
	// Event builds the version.published payload from the committed record (contracts/events.md).
	Event func(domain.VersionRecord) ([]byte, error)
}

// CommitPublish atomically turns an open upload session into a published version: version and file
// rows, the version.published outbox event and the session state change commit together or not at
// all (FR-004).
func (d *DB) CommitPublish(ctx context.Context, c CommitPublish) (domain.VersionRecord, domain.Event, error) {
	var (
		rec domain.VersionRecord
		ev  domain.Event
	)
	err := d.WithTx(ctx, func(tx Tx) error {
		s, err := requireOpen(ctx, tx, c.SessionID, c.Now)
		if err != nil {
			return err
		}
		var missing []string
		for _, f := range s.Files {
			if !f.Uploaded {
				missing = append(missing, f.Name)
			}
		}
		if len(missing) > 0 {
			return domain.Conflict(domain.ProblemConflict, "These declared files have not been uploaded yet: "+
				strings.Join(missing, ", ")+". Run the upload commands from publish_prepare first.")
		}

		clJSON, err := c.Changelog.MarshalJSON()
		if err != nil {
			return err
		}
		v := c.Version
		err = tx.QueryRowContext(ctx, `INSERT INTO version
			(project_id, version, rel, maj, min, channel_rank, channel_num, build, state, published_at, published_by,
			 changelog_json, changelog_md, changelog_text, changelog_html)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'published', ?, ?, ?, ?, ?, ?) RETURNING id`,
			s.ProjectID, v.String(), v.Release, v.Major, v.Minor, uint8(v.Channel), v.Counter, v.Build,
			ms(c.Now), c.PublishedBy, string(clJSON), c.Rendered.Markdown, c.Rendered.Text, c.Rendered.HTML).Scan(&rec.ID)
		if isUniqueViolation(err) {
			return versionExists(ctx, tx, s.ProjectID, v)
		}
		if err != nil {
			return fmt.Errorf("insert version: %w", err)
		}
		for i, f := range s.Files {
			if _, err := tx.ExecContext(ctx, `INSERT INTO file (version_id, name, role, sha256, size, content_type, ordinal)
				VALUES (?, ?, ?, (SELECT sha256 FROM staged_file WHERE session_id = ? AND name = ?), ?, ?, ?)`,
				rec.ID, f.Name, string(f.Role), s.ID, f.Name, f.Size, f.ContentType, i); err != nil {
				return fmt.Errorf("insert file: %w", err)
			}
			rec.Files = append(rec.Files, f.File)
		}
		if _, err := tx.ExecContext(ctx, "UPDATE upload_session SET state = 'committed' WHERE id = ?", s.ID); err != nil {
			return err
		}

		rec.ProjectID, rec.Project, rec.Version, rec.State = s.ProjectID, s.Project, v, domain.VersionPublished
		rec.PublishedAt, rec.PublishedBy = fromMS(ms(c.Now)), c.PublishedBy
		rec.Changelog, rec.Rendered = c.Changelog, c.Rendered
		payload, err := c.Event(rec)
		if err != nil {
			return err
		}
		ev, err = AppendEvent(ctx, tx, domain.Event{Type: domain.EventVersionPublished, Project: s.Project,
			Version: v.String(), OccurredAt: c.Now, Payload: payload})
		return err
	})
	if err != nil {
		return domain.VersionRecord{}, domain.Event{}, err
	}
	return rec, ev, nil
}

func versionExists(ctx context.Context, tx Tx, projectID int64, v domain.Version) error {
	var existing string
	err := tx.QueryRowContext(ctx, "SELECT version FROM version v WHERE v.project_id = ? AND "+versionKeyWhere,
		append([]any{projectID}, keyArgs(v.Key())...)...).Scan(&existing)
	if err != nil {
		return fmt.Errorf("look up existing version: %w", err)
	}
	detail := "Version " + v.String() + " already exists"
	if existing != v.String() {
		detail += " as " + existing + " (build metadata after '+' does not make a version distinct)"
	}
	return &domain.Error{Code: domain.ProblemVersionExists, Rule: domain.RuleVersionUnique, Field: "version",
		Value: v.String(), Detail: detail + ". Published versions are immutable; publish a higher version."}
}
