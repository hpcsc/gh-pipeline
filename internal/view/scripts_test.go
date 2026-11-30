//go:build unit

package view_test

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
		t.Run("the pages send the script of the board from the binary, at a path that holds the hash of its content, as JavaScript that the browser keeps for a year", func(t *testing.T) {
			pages := pagesOfPayments(t, t.TempDir())
			published, err := os.ReadFile(filepath.Join("scripts", "board.js"))
			require.NoError(t, err)
			hash := sha256.Sum256(published)
			path := scriptPathOfAPage(t, pages, "board.js")

			script := get(pages, path)

			require.Equal(t, http.StatusOK, script.Code)
			require.Contains(t, path, hex.EncodeToString(hash[:]))
			require.Equal(t, "text/javascript; charset=utf-8", script.Header().Get("Content-Type"))
			require.Equal(t, "public, max-age=31536000, immutable", script.Header().Get("Cache-Control"))
			require.Equal(t, string(published), script.Body.String())
		})

		t.Run("htmx 2.0.11 and htmx-ext-sse 2.2.4 are the files with the hashes that htmx.org publishes for them, and the pages send each from the binary", func(t *testing.T) {
			pages := pagesOfPayments(t, t.TempDir())
			published := map[string]string{
				"htmx.min.js":         "sha384-2OatzQy1H+Zd/IIrjr1TcuDGqLXeHhbooAyJY1KdQMKnr4LZ22k31GBLdYKHmVjg",
				"htmx-ext-sse.min.js": "sha384-A986SAtodyH8eg8x8irJnYUk7i9inVQqYigD6qZ9evobksGNIXfeFvDwLSHcp31N",
			}

			for file, hash := range published {
				content, err := os.ReadFile(filepath.Join("scripts", file))
				require.NoError(t, err)
				sum := sha512.Sum384(content)
				script := get(pages, scriptPathOfAPage(t, pages, file))

				require.Equal(t, hash, "sha384-"+base64.StdEncoding.EncodeToString(sum[:]), file)
				require.Equal(t, http.StatusOK, script.Code, file)
				require.Equal(t, "text/javascript; charset=utf-8", script.Header().Get("Content-Type"), file)
				require.Equal(t, string(content), script.Body.String(), file)
			}
		})

		t.Run("a path of no script answers 404, also with the hash of another content or the name of no script", func(t *testing.T) {
			pages := pagesOfPayments(t, t.TempDir())
			hash := strings.Split(scriptPathOfAPage(t, pages, "board.js"), "/")[2]
			otherHash := sha256.Sum256([]byte("another content of the script"))
			answers := map[string]int{}

			for _, path := range []string{"/scripts/" + hex.EncodeToString(otherHash[:]) + "/board.js", "/scripts/" + hash + "/missing.js", "/scripts/board.js", "/scripts/"} {
				answers[path] = get(pages, path).Code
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

func scriptPathOfAPage(t *testing.T, pages http.Handler, file string) string {
	return scriptPathOf(t, get(pages, "/repositories/octo-org/payments").Body.String(), file)
}
