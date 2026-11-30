package document

import (
	"bytes"
	"fmt"
	"io"
	"strings"

	"github.com/cli/go-gh/v2/pkg/asciisanitizer"
	"github.com/cli/go-gh/v2/pkg/jq"
	"github.com/cli/go-gh/v2/pkg/template"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/itchyny/gojq"
	"golang.org/x/text/transform"
)

type Terminal struct {
	Width int
	Color bool
}

type Filter struct {
	apply func(document io.Reader, filtered io.Writer) error
}

func JQFilter(expression string, terminal *Terminal) (Filter, error) {
	query, err := gojq.Parse(expression)
	if err == nil {
		_, err = gojq.Compile(query)
	}
	if err != nil {
		return Filter{}, fmt.Errorf("the jq expression of --jq is not valid: %w", err)
	}

	indent, color := "", false
	if terminal != nil {
		indent, color = "  ", terminal.Color
	}
	return Filter{apply: func(document io.Reader, filtered io.Writer) error {
		if err := jq.EvaluateFormatted(document, filtered, expression, indent, color); err != nil {
			return fmt.Errorf("the jq expression of --jq failed on the document: %w", err)
		}
		return nil
	}}, nil
}

func TemplateFilter(text string, terminal *Terminal) (Filter, error) {
	width, color := 80, false
	if terminal != nil {
		width, color = terminal.Width, terminal.Color
	}
	if err := template.New(io.Discard, width, color).Parse(text); err != nil {
		return Filter{}, fmt.Errorf("the template of --template is not valid: %w", err)
	}

	return Filter{apply: func(document io.Reader, filtered io.Writer) error {
		goTemplate := template.New(filtered, width, color)
		if err := goTemplate.Parse(text); err != nil {
			return fmt.Errorf("the template of --template is not valid: %w", err)
		}
		if err := goTemplate.Execute(document); err != nil {
			return fmt.Errorf("the template of --template failed on the document: %w", err)
		}
		return goTemplate.Flush()
	}}, nil
}

func (f Filter) Write(w io.Writer, p pipeline.Pipeline) error {
	if f.apply == nil {
		return Write(w, p)
	}

	var encoded bytes.Buffer
	if err := Write(&encoded, p); err != nil {
		return err
	}
	var filtered bytes.Buffer
	sanitized := transform.NewReader(strings.NewReader(unicodeEscapes.Replace(encoded.String())), &asciisanitizer.Sanitizer{JSON: true})
	if err := f.apply(sanitized, &filtered); err != nil {
		return err
	}
	_, err := filtered.WriteTo(w)
	return err
}

// \\ maps to itself, so the b or the f after an escaped backslash stays text
var unicodeEscapes = strings.NewReplacer(`\\`, `\\`, `\b`, `\u0008`, `\f`, `\u000c`)
