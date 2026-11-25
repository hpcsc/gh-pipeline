package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	_ "modernc.org/sqlite"
)

const timeLayout = "2006-01-02T15:04:05.000000000Z07:00"

var schema = []string{
	`CREATE TABLE IF NOT EXISTS installations (
		id INTEGER PRIMARY KEY,
		account TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS repositories (
		id INTEGER PRIMARY KEY,
		installation_id INTEGER NOT NULL,
		owner TEXT NOT NULL,
		name TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS deliveries (
		sequence INTEGER PRIMARY KEY,
		id TEXT NOT NULL UNIQUE,
		event TEXT NOT NULL,
		payload BLOB NOT NULL,
		received_at TEXT NOT NULL,
		worked_at TEXT
	)`,
	`CREATE INDEX IF NOT EXISTS deliveries_to_work ON deliveries (sequence) WHERE worked_at IS NULL`,
}

type Store struct {
	db *sql.DB
}

func Open(ctx context.Context, path string) (*Store, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("the server cannot open the store %s: %w", path, err)
	}
	info, err := file.Stat()
	_ = file.Close()
	if err != nil {
		return nil, fmt.Errorf("the server cannot open the store %s: %w", path, err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("the group or other users can open the store %s: give it mode 0600, for example with chmod 600 %s", path, path)
	}

	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("the server cannot open the store %s: %w", path, err)
	}
	address := url.URL{Scheme: "file", Path: absolute, RawQuery: "_pragma=busy_timeout(5000)&_journal_mode=WAL"}
	db, err := sql.Open("sqlite", address.String())
	if err != nil {
		return nil, fmt.Errorf("the server cannot open the store %s: %w", path, err)
	}

	s := &Store{db: db}
	if err := s.createSchema(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("the server cannot open the store %s: %w", path, err)
	}
	return s, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) KeepDelivery(ctx context.Context, delivery github.Delivery, receivedAt time.Time) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO deliveries (id, event, payload, received_at) VALUES (?, ?, ?, ?) ON CONFLICT (id) DO NOTHING`,
		delivery.ID, delivery.Event, delivery.Payload, receivedAt.UTC().Format(timeLayout),
	)
	if err != nil {
		return fmt.Errorf("the server cannot keep the delivery %s: %w", delivery.ID, err)
	}
	return nil
}

func (s *Store) DeliveryToWork(ctx context.Context) (github.Delivery, bool, error) {
	var delivery github.Delivery
	err := s.db.QueryRowContext(ctx, `SELECT id, event, payload FROM deliveries WHERE worked_at IS NULL ORDER BY sequence LIMIT 1`).
		Scan(&delivery.ID, &delivery.Event, &delivery.Payload)
	if errors.Is(err, sql.ErrNoRows) {
		return github.Delivery{}, false, nil
	}
	if err != nil {
		return github.Delivery{}, false, fmt.Errorf("the server cannot read the next delivery to work: %w", err)
	}
	return delivery, true, nil
}

func (s *Store) MarkWorked(ctx context.Context, deliveryID string) error {
	return s.markWorked(ctx, deliveryID, nil)
}

func (s *Store) MarkWorkedWith(ctx context.Context, deliveryID string, change github.InstallationChange) error {
	return s.markWorked(ctx, deliveryID, s.installationStatements(change))
}

func (s *Store) Repositories(ctx context.Context) ([]github.Repository, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, installation_id, owner, name FROM repositories ORDER BY owner, name`)
	if err != nil {
		return nil, fmt.Errorf("the server cannot read the repositories of the store: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var repositories []github.Repository
	for rows.Next() {
		var repository github.Repository
		if err := rows.Scan(&repository.ID, &repository.InstallationID, &repository.Owner, &repository.Name); err != nil {
			return nil, fmt.Errorf("the server cannot read the repositories of the store: %w", err)
		}
		repositories = append(repositories, repository)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("the server cannot read the repositories of the store: %w", err)
	}
	return repositories, nil
}

func (s *Store) markWorked(ctx context.Context, deliveryID string, statements []statement) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("the server cannot mark the delivery %s worked: %w", deliveryID, err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, statement := range statements {
		if _, err := tx.ExecContext(ctx, statement.sql, statement.args...); err != nil {
			return fmt.Errorf("the server cannot mark the delivery %s worked: %w", deliveryID, err)
		}
	}
	marked, err := tx.ExecContext(ctx, `UPDATE deliveries SET worked_at = ? WHERE id = ? AND worked_at IS NULL`, time.Now().UTC().Format(timeLayout), deliveryID)
	if err != nil {
		return fmt.Errorf("the server cannot mark the delivery %s worked: %w", deliveryID, err)
	}
	if count, _ := marked.RowsAffected(); count != 1 {
		return fmt.Errorf("the store holds no delivery %s that is not worked", deliveryID)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("the server cannot mark the delivery %s worked: %w", deliveryID, err)
	}
	return nil
}

func (s *Store) installationStatements(change github.InstallationChange) []statement {
	if change.Deleted {
		return []statement{
			{sql: `DELETE FROM repositories WHERE installation_id = ?`, args: []any{change.InstallationID}},
			{sql: `DELETE FROM installations WHERE id = ?`, args: []any{change.InstallationID}},
		}
	}

	statements := []statement{{
		sql:  `INSERT INTO installations (id, account) VALUES (?, ?) ON CONFLICT (id) DO UPDATE SET account = excluded.account`,
		args: []any{change.InstallationID, change.Account},
	}}
	for _, repository := range change.Added {
		statements = append(statements, statement{
			sql: `INSERT INTO repositories (id, installation_id, owner, name) VALUES (?, ?, ?, ?)
				ON CONFLICT (id) DO UPDATE SET installation_id = excluded.installation_id, owner = excluded.owner, name = excluded.name`,
			args: []any{repository.ID, change.InstallationID, repository.Owner, repository.Name},
		})
	}
	for _, repository := range change.Removed {
		statements = append(statements, statement{sql: `DELETE FROM repositories WHERE id = ?`, args: []any{repository.ID}})
	}
	return statements
}

func (s *Store) createSchema(ctx context.Context) error {
	for _, statement := range schema {
		if _, err := s.db.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}

type statement struct {
	sql  string
	args []any
}
