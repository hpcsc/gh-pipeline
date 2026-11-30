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
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAssets(t *testing.T) {
	t.Run("serve", func(t *testing.T) {
		t.Run("the pages send the script of the board from the binary, at a path that holds the hash of its content, as JavaScript that the browser keeps for a year", func(t *testing.T) {
			pages := pagesOfPayments(t, t.TempDir())
			published, err := os.ReadFile(filepath.Join("assets", "board.js"))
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
				content, err := os.ReadFile(filepath.Join("assets", file))
				require.NoError(t, err)
				sum := sha512.Sum384(content)
				script := get(pages, scriptPathOfAPage(t, pages, file))

				require.Equal(t, hash, "sha384-"+base64.StdEncoding.EncodeToString(sum[:]), file)
				require.Equal(t, http.StatusOK, script.Code, file)
				require.Equal(t, "text/javascript; charset=utf-8", script.Header().Get("Content-Type"), file)
				require.Equal(t, string(content), script.Body.String(), file)
			}
		})

		t.Run("each page links the stylesheet of the board, which the pages send as CSS that the browser keeps for a year", func(t *testing.T) {
			pages := pagesOfPayments(t, t.TempDir())

			for _, path := range []string{"/", "/repositories/octo-org/payments", "/repositories/octo-org/payments/environments"} {
				link := regexp.MustCompile(`<link rel="stylesheet" href="([^"]+)">`).FindStringSubmatch(get(pages, path).Body.String())
				require.NotNil(t, link, path)
				stylesheet := get(pages, link[1])

				require.Regexp(t, `^/assets/[0-9a-f]{64}/board\.css$`, link[1], path)
				require.Equal(t, http.StatusOK, stylesheet.Code, path)
				require.Equal(t, "text/css; charset=utf-8", stylesheet.Header().Get("Content-Type"), path)
				require.Equal(t, "public, max-age=31536000, immutable", stylesheet.Header().Get("Cache-Control"), path)
			}
		})

		t.Run("the stylesheet names each font of Inter and JetBrains Mono by the path at which the pages send it, as woff2 from the binary", func(t *testing.T) {
			pages := pagesOfPayments(t, t.TempDir())
			styles := stylesheetOf(t, pages, get(pages, "/").Body.String())
			fonts := map[string]bool{}

			for _, found := range regexp.MustCompile(`url\("(/assets/[0-9a-f]{64}/([^"]+))"\)`).FindAllStringSubmatch(styles, -1) {
				published, err := os.ReadFile(filepath.Join("assets", found[2]))
				require.NoError(t, err)
				font := get(pages, found[1])
				require.Equal(t, http.StatusOK, font.Code, found[2])
				require.Equal(t, "font/woff2", font.Header().Get("Content-Type"), found[2])
				require.Equal(t, string(published), font.Body.String(), found[2])
				fonts[found[2]] = true
			}

			require.Equal(t, map[string]bool{
				"Inter-Regular.woff2":         true,
				"Inter-Medium.woff2":          true,
				"Inter-SemiBold.woff2":        true,
				"JetBrainsMono-Regular.woff2": true,
				"JetBrainsMono-Medium.woff2":  true,
			}, fonts)
			require.NotRegexp(t, `url\("(Inter|JetBrainsMono)-`, styles)
		})

		t.Run("a file of the assets with no type of content, such as the license of a font, has no path", func(t *testing.T) {
			pages := pagesOfPayments(t, t.TempDir())
			styles := stylesheetOf(t, pages, get(pages, "/").Body.String())
			hash := strings.Split(regexp.MustCompile(`/assets/([0-9a-f]{64})/Inter-Regular\.woff2`).FindString(styles), "/")[2]

			answers := map[string]int{}
			for _, license := range []string{"Inter-LICENSE.txt", "JetBrains-Mono-LICENSE.txt"} {
				answers[license] = get(pages, "/assets/"+hash+"/"+license).Code
			}

			require.Equal(t, map[string]int{"Inter-LICENSE.txt": http.StatusNotFound, "JetBrains-Mono-LICENSE.txt": http.StatusNotFound}, answers)
		})

		t.Run("a path of no asset answers 404, also with the hash of another content or the name of no asset", func(t *testing.T) {
			pages := pagesOfPayments(t, t.TempDir())
			hash := strings.Split(scriptPathOfAPage(t, pages, "board.js"), "/")[2]
			otherHash := sha256.Sum256([]byte("another content of the script"))
			answers := map[string]int{}

			for _, path := range []string{"/assets/" + hex.EncodeToString(otherHash[:]) + "/board.js", "/assets/" + hash + "/missing.js", "/assets/board.js", "/assets/"} {
				answers[path] = get(pages, path).Code
			}

			require.Equal(t, map[string]int{
				"/assets/" + hex.EncodeToString(otherHash[:]) + "/board.js": http.StatusNotFound,
				"/assets/" + hash + "/missing.js":                           http.StatusNotFound,
				"/assets/board.js":                                          http.StatusNotFound,
				"/assets/":                                                  http.StatusNotFound,
			}, answers)
		})
	})
}

func scriptPathOfAPage(t *testing.T, pages http.Handler, file string) string {
	return scriptPathOf(t, get(pages, "/repositories/octo-org/payments").Body.String(), file)
}
