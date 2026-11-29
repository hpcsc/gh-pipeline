//go:build unit

package text_test

import (
	"bytes"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/cli/text"
	"github.com/stretchr/testify/require"
)

func TestWriteRefreshError(t *testing.T) {
	sydney := time.FixedZone("AEDT", 11*60*60)
	at := time.Date(2026, 11, 29, 15, 4, 5, 0, sydney)

	t.Run("write", func(t *testing.T) {
		t.Run("is one line with the time of the refresh, the error, and the wait until the next refresh tries again", func(t *testing.T) {
			var out bytes.Buffer

			err := text.WriteRefreshError(&out, errors.New("github.com answered 502: Bad Gateway"), at, 15*time.Second)

			require.NoError(t, err)
			require.Equal(t, "15:04:05  the refresh cannot reach GitHub: github.com answered 502: Bad Gateway; the next refresh tries again in 15s\n", out.String())
		})

		t.Run("leaves out the control characters of the error, so that an answer cannot move the cursor and the line stays one line", func(t *testing.T) {
			var out bytes.Buffer

			err := text.WriteRefreshError(&out, errors.New("github.com answered 500:\r\x1b[2K\nServer Error\x07"), at, 15*time.Second)

			require.NoError(t, err)
			require.Equal(t, "15:04:05  the refresh cannot reach GitHub: github.com answered 500:[2KServer Error; the next refresh tries again in 15s\n", out.String())
		})

		t.Run("a writer that fails gives its error", func(t *testing.T) {
			err := text.WriteRefreshError(closedPipe{}, errors.New("connection refused"), at, 15*time.Second)

			require.ErrorIs(t, err, io.ErrClosedPipe)
		})
	})
}
