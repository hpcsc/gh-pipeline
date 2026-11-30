package text

import (
	"fmt"
	"io"

	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

func WriteResult(w io.Writer, p pipeline.Pipeline, colors Colors) error {
	result, ok := p.Result()
	if !ok {
		return nil
	}

	ended, _ := p.EndedAt()
	duration, _ := p.Duration(ended)
	_, err := fmt.Fprintf(w, "\n%s %s  First queued run to last job: %s\n", colors.state(result, Icon(result)), colors.state(result, string(result)), Duration(duration))
	return err
}
