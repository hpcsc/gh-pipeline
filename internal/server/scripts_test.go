//go:build unit

package server_test

import (
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestScripts(t *testing.T) {
	t.Run("serve", func(t *testing.T) {
		t.Run("the board sends the script of the board from the binary, at a path that holds the hash of its content, as JavaScript that the browser keeps for a year", func(t *testing.T) {
			board := boardAfterSetupAt(t, "https://board.example.com")
			published, err := os.ReadFile(filepath.Join("scripts", "board.js"))
			require.NoError(t, err)
			hash := sha256.Sum256(published)
			path := scriptPathOfTheBoard(t, "board.js")

			script := get(board, path)

			require.Equal(t, http.StatusOK, script.Code)
			require.Contains(t, path, hex.EncodeToString(hash[:]))
			require.Equal(t, "text/javascript; charset=utf-8", script.Header().Get("Content-Type"))
			require.Equal(t, "public, max-age=31536000, immutable", script.Header().Get("Cache-Control"))
			require.Equal(t, string(published), script.Body.String())
		})

		t.Run("htmx 2.0.11 and htmx-ext-sse 2.2.4 are the files with the hashes that htmx.org publishes for them, and the board sends each from the binary", func(t *testing.T) {
			board := boardAfterSetupAt(t, "https://board.example.com")
			published := map[string]string{
				"htmx.min.js":         "sha384-2OatzQy1H+Zd/IIrjr1TcuDGqLXeHhbooAyJY1KdQMKnr4LZ22k31GBLdYKHmVjg",
				"htmx-ext-sse.min.js": "sha384-A986SAtodyH8eg8x8irJnYUk7i9inVQqYigD6qZ9evobksGNIXfeFvDwLSHcp31N",
			}

			for file, hash := range published {
				content, err := os.ReadFile(filepath.Join("scripts", file))
				require.NoError(t, err)
				sum := sha512.Sum384(content)
				script := get(board, scriptPathOfTheBoard(t, file))

				require.Equal(t, hash, "sha384-"+base64.StdEncoding.EncodeToString(sum[:]), file)
				require.Equal(t, http.StatusOK, script.Code, file)
				require.Equal(t, "text/javascript; charset=utf-8", script.Header().Get("Content-Type"), file)
				require.Equal(t, string(content), script.Body.String(), file)
			}
		})

		t.Run("a script needs no sign-in before the setup ends", func(t *testing.T) {
			board, err := newBoard(t, config(t.TempDir(), "https://board.example.com"))
			require.NoError(t, err)
			published, err := os.ReadFile(filepath.Join("scripts", "board.js"))
			require.NoError(t, err)

			script := get(board, scriptPathOfTheBoard(t, "board.js"))

			require.Equal(t, http.StatusOK, script.Code)
			require.Equal(t, string(published), script.Body.String())
		})

		t.Run("a path of no script answers 404 with no sign-in, also with the hash of another content or the name of no script", func(t *testing.T) {
			board := boardAfterSetupAt(t, "https://board.example.com")
			hash := strings.Split(scriptPathOfTheBoard(t, "board.js"), "/")[2]
			otherHash := sha256.Sum256([]byte("another content of the script"))
			answers := map[string]int{}

			for _, path := range []string{"/scripts/" + hex.EncodeToString(otherHash[:]) + "/board.js", "/scripts/" + hash + "/missing.js", "/scripts/board.js", "/scripts/"} {
				answers[path] = get(board, path).Code
			}

			require.Equal(t, map[string]int{
				"/scripts/" + hex.EncodeToString(otherHash[:]) + "/board.js": http.StatusNotFound,
				"/scripts/" + hash + "/missing.js":                           http.StatusNotFound,
				"/scripts/board.js":                                          http.StatusNotFound,
				"/scripts/":                                                  http.StatusNotFound,
			}, answers)
		})
	})
}

func scriptPathOfTheBoard(t *testing.T, file string) string {
	board, viewer := boardWithPayments(t, t.TempDir())
	return scriptPathOf(t, getAs(board, "/repositories/octo-org/payments", viewer).Body.String(), file)
}
