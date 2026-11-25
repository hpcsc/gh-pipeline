//go:build unit

package store_test

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/hpcsc/gh-pipeline/internal/store"
	"github.com/stretchr/testify/require"
)

func TestStore(t *testing.T) {
	t.Run("open", func(t *testing.T) {
		t.Run("the store and the files that SQLite adds beside it, in WAL mode, can be opened only by the user of the server", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")

			openStore(t, path)

			require.Equal(t, map[string]os.FileMode{
				"board.db":     0o600,
				"board.db-shm": 0o600,
				"board.db-wal": 0o600,
			}, modesInFolderOf(t, path))
		})

		t.Run("the first open creates the tables of installations, repositories and deliveries", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")

			openStore(t, path)

			var tables []string
			rows, err := asOperator(t, path).Query(`SELECT name FROM sqlite_master WHERE type = 'table' ORDER BY name`)
			require.NoError(t, err)
			for rows.Next() {
				var table string
				require.NoError(t, rows.Scan(&table))
				tables = append(tables, table)
			}
			require.NoError(t, rows.Err())
			require.Equal(t, []string{"deliveries", "installations", "repositories"}, tables)
		})

		t.Run("an open of a store keeps the rows that were in it", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			first, err := store.Open(context.Background(), path)
			require.NoError(t, err)
			require.NoError(t, first.Close())
			operator := asOperator(t, path)
			_, err = operator.Exec(`INSERT INTO installations (id, account) VALUES (52817394, 'octo-org')`)
			require.NoError(t, err)

			openStore(t, path)

			var account string
			require.NoError(t, operator.QueryRow(`SELECT account FROM installations WHERE id = 52817394`).Scan(&account))
			require.Equal(t, "octo-org", account)
		})

		t.Run("a file that is not a SQLite database is refused with a message that names the file", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			require.NoError(t, os.WriteFile(path, []byte("the notes of an operator, which are not a database"), 0o600))

			_, err := store.Open(context.Background(), path)

			require.ErrorContains(t, err, "the server cannot open the store "+path)
		})

		t.Run("a store in a folder whose name has a space, a question mark and a hash is the file of that name", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board data?team=payments#1", "board.db")
			require.NoError(t, os.Mkdir(filepath.Dir(path), 0o700))

			openStore(t, path)

			require.Equal(t, map[string]os.FileMode{
				"board.db":     0o600,
				"board.db-shm": 0o600,
				"board.db-wal": 0o600,
			}, modesInFolderOf(t, path))
		})

		t.Run("a relative path opens the store under the working folder", func(t *testing.T) {
			folder := t.TempDir()
			t.Chdir(folder)

			openStore(t, "board.db")

			require.Equal(t, map[string]os.FileMode{
				"board.db":     0o600,
				"board.db-shm": 0o600,
				"board.db-wal": 0o600,
			}, modesInFolderOf(t, filepath.Join(folder, "board.db")))
		})

		t.Run("a file in a folder that does not exist is refused with a message that names the file and says that the file does not exist", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "missing", "board.db")

			_, err := store.Open(context.Background(), path)

			require.ErrorContains(t, err, "the server cannot open the store "+path)
			require.ErrorIs(t, err, fs.ErrNotExist)
		})

		for _, mode := range []os.FileMode{0o644, 0o640, 0o604, 0o620, 0o602, 0o610, 0o601} {
			t.Run(fmt.Sprintf("a store with mode %#o, which the group or other users can open, is refused with a message that names the file and says to give it mode 0600", mode), func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "board.db")
				first, err := store.Open(context.Background(), path)
				require.NoError(t, err)
				require.NoError(t, first.Close())
				require.NoError(t, os.Chmod(path, mode))

				_, err = store.Open(context.Background(), path)

				require.ErrorContains(t, err, "the group or other users can open the store "+path+": give it mode 0600")
			})
		}
	})

	t.Run("close", func(t *testing.T) {
		t.Run("leaves the store with no file of SQLite beside it", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "board.db")
			opened, err := store.Open(context.Background(), path)
			require.NoError(t, err)

			require.NoError(t, opened.Close())

			require.Equal(t, map[string]os.FileMode{"board.db": 0o600}, modesInFolderOf(t, path))
		})
	})
}

func openStore(t *testing.T, path string) *store.Store {
	opened, err := store.Open(context.Background(), path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = opened.Close() })
	return opened
}

func asOperator(t *testing.T, path string) *sql.DB {
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func modesInFolderOf(t *testing.T, path string) map[string]os.FileMode {
	entries, err := os.ReadDir(filepath.Dir(path))
	require.NoError(t, err)
	modes := map[string]os.FileMode{}
	for _, entry := range entries {
		info, err := entry.Info()
		require.NoError(t, err)
		modes[entry.Name()] = info.Mode().Perm()
	}
	return modes
}
