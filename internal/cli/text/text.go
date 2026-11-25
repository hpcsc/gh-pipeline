package text

import (
	"fmt"
	"io"
	"strings"
	"unicode"

	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

func Write(w io.Writer, commit pipeline.Commit) error {
	_, err := fmt.Fprintf(w, "%s  %s\n", commit.ShortSHA(), withoutControlCharacters(commit.Subject))
	return err
}

func withoutControlCharacters(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}
