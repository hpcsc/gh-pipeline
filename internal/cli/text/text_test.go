//go:build unit

package text_test

import (
	"bytes"
	"io"
	"testing"

	"github.com/hpcsc/gh-pipeline/internal/cli/text"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/stretchr/testify/require"
)

func TestWrite(t *testing.T) {
	t.Run("commit line", func(t *testing.T) {
		t.Run("is the short sha, two spaces and the subject", func(t *testing.T) {
			var out bytes.Buffer

			err := text.Write(&out, pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry to the payment client"})

			require.NoError(t, err)
			require.Equal(t, "3f2a1c9  Add a retry to the payment client\n", out.String())
		})

		t.Run("leaves out the control characters of the subject, so that a commit cannot move the cursor or write to the terminal", func(t *testing.T) {
			var out bytes.Buffer

			err := text.Write(&out, pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry\r\x1b[2K\u009b2Jdeadbee  Release approved\x07"})

			require.NoError(t, err)
			require.Equal(t, "3f2a1c9  Add a retry[2K2Jdeadbee  Release approved\n", out.String())
		})

		t.Run("a writer that fails gives its error", func(t *testing.T) {
			err := text.Write(closedPipe{}, pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry to the payment client"})

			require.ErrorIs(t, err, io.ErrClosedPipe)
		})
	})
}

type closedPipe struct{}

func (closedPipe) Write([]byte) (int, error) {
	return 0, io.ErrClosedPipe
}
