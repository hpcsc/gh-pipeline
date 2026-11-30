//go:build unit

package document_test

import (
	"bytes"
	"io"
	"regexp"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/cli/document"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/stretchr/testify/require"
)

func TestFilter(t *testing.T) {
	commit := pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry to the payment client"}
	created := time.Date(2026, 11, 20, 9, 14, 10, 0, time.UTC)
	ci := pipeline.Run{ID: 30433701, WorkflowName: "CI", Event: "push", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433701", CreatedAt: created}
	deployStaging := pipeline.Run{ID: 30433705, WorkflowName: "Deploy", Event: "workflow_run", Status: "completed", Conclusion: "success", Attempt: 1, URL: "https://github.com/octo-org/payments/actions/runs/30433705", CreatedAt: created.Add(3 * time.Minute)}
	deployProduction := pipeline.Run{ID: 30433709, WorkflowName: "Deploy", Event: "workflow_run", Status: "completed", Conclusion: "failure", Attempt: 2, URL: "https://github.com/octo-org/payments/actions/runs/30433709", CreatedAt: created.Add(4 * time.Minute)}
	threeRuns := pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{ci, deployStaging, deployProduction}}
	withJob := func(environment string) pipeline.Pipeline {
		run := ci
		run.Jobs = []pipeline.Job{{ID: 86201101, Name: "deploy", Status: "completed", Conclusion: "success", Environment: environment}}
		return pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{run}}
	}

	t.Run("no filter", func(t *testing.T) {
		t.Run("a filter with no expression and no template writes the same bytes as the document", func(t *testing.T) {
			withControlCharacter := withJob("production\x1b[31m")

			require.Equal(t, writtenDocument(t, withControlCharacter), filtered(t, document.Filter{}, withControlCharacter))
		})

		t.Run("a writer that fails gives its error", func(t *testing.T) {
			err := document.Filter{}.Write(closedPipe{}, threeRuns)

			require.ErrorIs(t, err, io.ErrClosedPipe)
		})
	})

	t.Run("jq", func(t *testing.T) {
		t.Run("an expression writes each string it gives as raw text on its own line", func(t *testing.T) {
			filter := jqFilter(t, `.runs[] | select(.workflowName == "Deploy") | .conclusion`, nil)

			require.Equal(t, "success\nfailure\n", filtered(t, filter, threeRuns))
		})

		t.Run("an expression writes the full ID of a run", func(t *testing.T) {
			filter := jqFilter(t, `.runs[0].id`, nil)

			require.Equal(t, "30433701\n", filtered(t, filter, threeRuns))
		})

		t.Run("an expression writes a number, a boolean and null as raw text on their own lines", func(t *testing.T) {
			filter := jqFilter(t, `.runs[2].attempt, (.runs[0].upstream == null), .runs[0].upstream`, nil)

			require.Equal(t, "2\ntrue\n\n", filtered(t, filter, threeRuns))
		})

		t.Run("an expression that gojq cannot parse is refused when the filter is made", func(t *testing.T) {
			_, err := document.JQFilter(`.runs[`, nil)

			requireErrorStarts(t, err, "the jq expression of --jq is not valid: ")
			require.ErrorContains(t, err, "unexpected EOF")
		})

		t.Run("an expression that gojq cannot compile is refused when the filter is made", func(t *testing.T) {
			_, err := document.JQFilter(`nosuch(1)`, nil)

			requireErrorStarts(t, err, "the jq expression of --jq is not valid: ")
			require.ErrorContains(t, err, "nosuch/1")
		})

		t.Run("an expression that fails only on some documents is not refused when the filter is made", func(t *testing.T) {
			filter, err := document.JQFilter(`.runs[0].jobs[] | .name`, nil)

			require.NoError(t, err)
			require.Equal(t, "deploy\n", filtered(t, filter, withJob("")))
		})

		t.Run("an expression that fails on the document writes nothing, also not what it gave before the failure, and gives an error that names --jq", func(t *testing.T) {
			filter := jqFilter(t, `.commit.sha, .runs.id`, nil)
			var out bytes.Buffer

			err := filter.Write(&out, threeRuns)

			requireErrorStarts(t, err, "the jq expression of --jq failed on the document: ")
			require.ErrorContains(t, err, "expected an object")
			require.Empty(t, out.String())
		})

		t.Run("a writer that fails gives its error", func(t *testing.T) {
			err := jqFilter(t, `.runs[0].id`, nil).Write(closedPipe{}, threeRuns)

			require.ErrorIs(t, err, io.ErrClosedPipe)
		})
	})

	t.Run("template", func(t *testing.T) {
		t.Run("a template writes its text over the document", func(t *testing.T) {
			filter := templateFilter(t, `{{range .runs}}{{.workflowName}} {{.conclusion}}{{"\n"}}{{end}}`, nil)

			require.Equal(t, "CI success\nDeploy success\nDeploy failure\n", filtered(t, filter, threeRuns))
		})

		t.Run("tablerow writes the full ID of each run, and a table that the template does not render is written at the end", func(t *testing.T) {
			filter := templateFilter(t, `{{range .runs}}{{tablerow .workflowName .id}}{{end}}`, nil)

			require.Equal(t, "CI      30433701\nDeploy  30433705\nDeploy  30433709\n", filtered(t, filter, threeRuns))
		})

		t.Run("a template has the functions of gh, such as join, pluck, timefmt and truncate, and the sprig function hasPrefix", func(t *testing.T) {
			filter := templateFilter(t, `{{join ", " (pluck "workflowName" .runs)}}|{{timefmt "02 Jan 2006" (index .runs 0).createdAt}}|{{truncate 11 .commit.subject}}|{{hasPrefix "Add" .commit.subject}}`, nil)

			require.Equal(t, "CI, Deploy, Deploy|20 Nov 2026|Add a re...|true", filtered(t, filter, threeRuns))
		})

		t.Run("timeago counts from the time of the write, also when the filter was made two hours before the write", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				started := pipeline.Run{ID: 30433701, WorkflowName: "CI", Status: "in_progress", CreatedAt: time.Now()}
				filter := templateFilter(t, `{{range .runs}}{{timeago .createdAt}}{{end}}`, nil)

				time.Sleep(2 * time.Hour)

				require.Equal(t, "2 hours ago", filtered(t, filter, pipeline.Pipeline{Commit: commit, Runs: []pipeline.Run{started}}))
			})
		})

		t.Run("a template that does not parse is refused when the filter is made", func(t *testing.T) {
			_, err := document.TemplateFilter(`{{.runs`, nil)

			requireErrorStarts(t, err, "the template of --template is not valid: ")
			require.ErrorContains(t, err, "unclosed action")
		})

		t.Run("a template that names a function that does not exist is refused when the filter is made", func(t *testing.T) {
			_, err := document.TemplateFilter(`{{nosuch}}`, nil)

			requireErrorStarts(t, err, "the template of --template is not valid: ")
			require.ErrorContains(t, err, `"nosuch" not defined`)
		})

		t.Run("a template that fails on the document writes nothing, also not the text before the failure, and gives an error that names --template", func(t *testing.T) {
			filter := templateFilter(t, `{{.commit.sha}}{{.runs.id}}`, nil)
			var out bytes.Buffer

			err := filter.Write(&out, threeRuns)

			requireErrorStarts(t, err, "the template of --template failed on the document: ")
			require.ErrorContains(t, err, "can't evaluate field id")
			require.Empty(t, out.String())
		})
	})

	t.Run("terminal", func(t *testing.T) {
		const indentedCommit = `{
  "sha": "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b",
  "subject": "Add a retry to the payment client"
}
`

		t.Run("with no terminal, an object or a list of a jq expression is JSON on one line with no color", func(t *testing.T) {
			filter := jqFilter(t, `.commit, [.runs[].id]`, nil)

			require.Equal(t, `{"sha":"3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b","subject":"Add a retry to the payment client"}
[30433701,30433705,30433709]
`, filtered(t, filter, threeRuns))
		})

		t.Run("in a terminal that shows color, a JSON value of a jq expression is indented with two spaces and colored", func(t *testing.T) {
			filter := jqFilter(t, `.commit`, &document.Terminal{Width: 120, Color: true})

			written := filtered(t, filter, threeRuns)

			require.Contains(t, written, "\x1b[")
			require.Equal(t, indentedCommit, withNoColor(written))
		})

		t.Run("in a terminal that shows no color, a JSON value of a jq expression is indented with two spaces with no color", func(t *testing.T) {
			filter := jqFilter(t, `.commit`, &document.Terminal{Width: 120, Color: false})

			require.Equal(t, indentedCommit, filtered(t, filter, threeRuns))
		})

		t.Run("a template gets the width of the terminal for tablerow", func(t *testing.T) {
			longSubject := pipeline.Pipeline{Commit: pipeline.Commit{SHA: commit.SHA, Subject: strings.Repeat("retry ", 20)}}
			filter := templateFilter(t, `{{tablerow .commit.subject}}`, &document.Terminal{Width: 30, Color: false})

			require.Equal(t, strings.Repeat("retry ", 20)[:27]+"...\n", filtered(t, filter, longSubject))
		})

		t.Run("with no terminal, a template gets the width 80 for tablerow", func(t *testing.T) {
			longSubject := pipeline.Pipeline{Commit: pipeline.Commit{SHA: commit.SHA, Subject: strings.Repeat("retry ", 20)}}
			filter := templateFilter(t, `{{tablerow .commit.subject}}`, nil)

			require.Equal(t, strings.Repeat("retry ", 20)[:77]+"...\n", filtered(t, filter, longSubject))
		})

		t.Run("autocolor colors in a terminal that shows color", func(t *testing.T) {
			filter := templateFilter(t, `{{autocolor "red" .commit.subject}}`, &document.Terminal{Width: 80, Color: true})

			written := filtered(t, filter, threeRuns)

			require.Contains(t, written, "\x1b[")
			require.Equal(t, "Add a retry to the payment client", withNoColor(written))
		})

		t.Run("autocolor writes no color in a terminal that shows no color", func(t *testing.T) {
			filter := templateFilter(t, `{{autocolor "red" .commit.subject}}`, &document.Terminal{Width: 80, Color: false})

			require.Equal(t, "Add a retry to the payment client", filtered(t, filter, threeRuns))
		})

		t.Run("autocolor writes no color with no terminal", func(t *testing.T) {
			filter := templateFilter(t, `{{autocolor "red" .commit.subject}}`, nil)

			require.Equal(t, "Add a retry to the payment client", filtered(t, filter, threeRuns))
		})
	})

	t.Run("the text of values", func(t *testing.T) {
		withControlCharacters := withJob("production\x1b[31m\u009b2J")

		t.Run("a jq expression reads each control character of a value as caret text", func(t *testing.T) {
			filter := jqFilter(t, `.runs[0].jobs[0].environment`, nil)

			require.Equal(t, "production^[[31m^[2J\n", filtered(t, filter, withControlCharacters))
		})

		t.Run("a template reads each control character of a value as caret text", func(t *testing.T) {
			filter := templateFilter(t, `{{range .runs}}{{range .jobs}}{{.environment}}{{end}}{{end}}`, nil)

			require.Equal(t, "production^[[31m^[2J", filtered(t, filter, withControlCharacters))
		})

		t.Run("a backspace and a form feed are caret text, and a backslash before a b or an f stays text", func(t *testing.T) {
			filter := jqFilter(t, `.runs[0].jobs[0].environment`, nil)

			require.Equal(t, "success^H^H^Hfailure^Lend\\b\\f\n", filtered(t, filter, withJob("success\b\b\bfailure\fend\\b\\f")))
		})
	})
}

func jqFilter(t *testing.T, expression string, terminal *document.Terminal) document.Filter {
	t.Helper()
	filter, err := document.JQFilter(expression, terminal)
	require.NoError(t, err)
	return filter
}

func templateFilter(t *testing.T, text string, terminal *document.Terminal) document.Filter {
	t.Helper()
	filter, err := document.TemplateFilter(text, terminal)
	require.NoError(t, err)
	return filter
}

func filtered(t *testing.T, filter document.Filter, p pipeline.Pipeline) string {
	t.Helper()
	var out bytes.Buffer
	require.NoError(t, filter.Write(&out, p))
	return out.String()
}

var colorSequence = regexp.MustCompile("\x1b\\[[0-9;]*m")

func withNoColor(text string) string {
	return colorSequence.ReplaceAllString(text, "")
}

func requireErrorStarts(t *testing.T, err error, prefix string) {
	t.Helper()
	require.Error(t, err)
	require.True(t, strings.HasPrefix(err.Error(), prefix), err.Error())
}
