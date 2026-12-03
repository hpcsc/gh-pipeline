package workflow

import (
	"strconv"
	"strings"

	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/rhysd/actionlint"
)

const expressionStart = "${{"

type values struct {
	known      map[string]any
	nullInputs bool
}

func newValues(workflowName string, run pipeline.Run, repository string, sha string) values {
	owner, _, _ := strings.Cut(repository, "/")
	known := map[string]any{
		"github.workflow":         workflowName,
		"github.event_name":       run.Event,
		"github.run_id":           strconv.FormatInt(run.ID, 10),
		"github.run_attempt":      strconv.Itoa(run.Attempt),
		"github.actor":            run.Actor,
		"github.repository":       repository,
		"github.repository_owner": owner,
	}
	if run.Event == "push" || run.Event == "workflow_dispatch" {
		known["github.sha"] = sha
	}
	if run.Event != "pull_request" && run.Event != "pull_request_target" {
		known["github.head_ref"] = ""
		known["github.base_ref"] = ""
	}
	if !strings.HasPrefix(run.Event, "pull_request") {
		known["github.event.pull_request.number"] = nil
		known["github.event.number"] = nil
	}
	return values{known: known, nullInputs: run.Event != "workflow_dispatch" && run.Event != "workflow_call"}
}

func (v values) groupOf(key string) pipeline.ConcurrencyGroup {
	var name strings.Builder
	for {
		start := strings.Index(key, expressionStart)
		if start == -1 {
			name.WriteString(key)
			return pipeline.ConcurrencyGroup{Name: name.String()}
		}
		name.WriteString(key[:start])
		key = key[start+len(expressionStart):]
		lexer := actionlint.NewExprLexer(key)
		node, err := actionlint.NewExprParser().Parse(lexer)
		if err != nil {
			return pipeline.ConcurrencyGroup{}
		}
		result, unknown, ok := v.evaluate(node)
		if !ok {
			return pipeline.ConcurrencyGroup{Unknown: unknown}
		}
		name.WriteString(v.textOf(result))
		key = key[lexer.Offset():]
	}
}

func (v values) evaluate(node actionlint.ExprNode) (any, string, bool) {
	switch node.(type) {
	case *actionlint.VariableNode, *actionlint.ObjectDerefNode:
		path, ok := v.pathOf(node)
		if !ok {
			return nil, "", false
		}
		return v.valueAt(path)
	default:
		return nil, "", false
	}
}

func (v values) pathOf(node actionlint.ExprNode) ([]string, bool) {
	switch n := node.(type) {
	case *actionlint.VariableNode:
		return []string{n.Name}, true
	case *actionlint.ObjectDerefNode:
		path, ok := v.pathOf(n.Receiver)
		if !ok {
			return nil, false
		}
		return append(path, n.Property), true
	default:
		return nil, false
	}
}

func (v values) valueAt(path []string) (any, string, bool) {
	name := strings.Join(path, ".")
	if value, known := v.known[name]; known {
		return value, "", true
	}
	if v.nullInputs && len(path) >= 2 && path[0] == "inputs" {
		return nil, "", true
	}
	return nil, name, false
}

func (v values) textOf(value any) string {
	text, _ := value.(string)
	return text
}
