package store

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	_ "modernc.org/sqlite"
)

const timeLayout = "2006-01-02T15:04:05.000000000Z07:00"

var tables = []string{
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
	if err := s.createTables(ctx); err != nil {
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

func (s *Store) createTables(ctx context.Context) error {
	for _, table := range tables {
		if _, err := s.db.ExecContext(ctx, table); err != nil {
			return err
		}
	}
	return nil
}
