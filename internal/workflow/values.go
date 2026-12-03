package workflow

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/rhysd/actionlint"
)

const (
	expressionStart = "${{"
	maxTextLength   = 1000
)

var eventsWithRefOfHeadBranch = []string{"push", "workflow_dispatch", "schedule", "workflow_run"}

type values struct {
	known      map[string]any
	nullInputs bool
}

func newValues(w Workflow, run pipeline.Run, repository string, sha string) values {
	owner, _, _ := strings.Cut(repository, "/")
	known := map[string]any{
		"github.workflow":         cmp.Or(w.name, run.WorkflowPath),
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
	} else if run.HeadBranch != "" {
		known["github.head_ref"] = run.HeadBranch
	}
	if run.HeadBranch != "" && slices.Contains(eventsWithRefOfHeadBranch, run.Event) {
		refPrefix, refType := "refs/heads/", "branch"
		if run.Event == "push" && w.pushTriggerNamesOnlyTags {
			refPrefix, refType = "refs/tags/", "tag"
		}
		known["github.ref"] = refPrefix + run.HeadBranch
		known["github.ref_name"] = run.HeadBranch
		known["github.ref_type"] = refType
	}
	if !strings.HasPrefix(run.Event, "pull_request") {
		known["github.event.pull_request.number"] = nil
		known["github.event.number"] = nil
	}
	return values{known: known, nullInputs: run.Event != "workflow_dispatch" && run.Event != "workflow_call"}
}

func (v values) withJob(key string) values {
	known := maps.Clone(v.known)
	known["github.job"] = key
	return values{known: known, nullInputs: v.nullInputs}
}

func (v values) groupOf(concurrency string) pipeline.ConcurrencyGroup {
	if len(concurrency) > maxTextLength {
		return pipeline.ConcurrencyGroup{}
	}
	var name strings.Builder
	rest := concurrency
	for {
		text, afterStart, found := strings.Cut(rest, expressionStart)
		name.WriteString(text)
		if name.Len() > maxTextLength {
			return pipeline.ConcurrencyGroup{}
		}
		if !found {
			return pipeline.ConcurrencyGroup{Name: name.String()}
		}
		lexer := actionlint.NewExprLexer(afterStart)
		node, err := actionlint.NewExprParser().Parse(lexer)
		if err != nil {
			return pipeline.ConcurrencyGroup{}
		}
		result, unknown, ok := v.evaluate(node)
		if !ok {
			return pipeline.ConcurrencyGroup{Unknown: unknown}
		}
		name.WriteString(v.textOf(result))
		rest = afterStart[lexer.Offset():]
	}
}

func (v values) evaluate(node actionlint.ExprNode) (any, string, bool) {
	switch n := node.(type) {
	case *actionlint.NullNode:
		return nil, "", true
	case *actionlint.BoolNode:
		return n.Value, "", true
	case *actionlint.IntNode:
		return float64(n.Value), "", true
	case *actionlint.FloatNode:
		return n.Value, "", true
	case *actionlint.StringNode:
		return n.Value, "", true
	case *actionlint.VariableNode, *actionlint.ObjectDerefNode, *actionlint.IndexAccessNode:
		path, unknown, ok := v.pathOf(node)
		if !ok {
			return nil, unknown, false
		}
		return v.valueAt(path)
	case *actionlint.NotOpNode:
		operand, unknown, ok := v.evaluate(n.Operand)
		if !ok {
			return nil, unknown, false
		}
		return !v.truthy(operand), "", true
	case *actionlint.LogicalOpNode:
		left, unknown, ok := v.evaluate(n.Left)
		if !ok {
			return nil, unknown, false
		}
		if v.truthy(left) == (n.Kind == actionlint.LogicalOpNodeKindOr) {
			return left, "", true
		}
		return v.evaluate(n.Right)
	case *actionlint.CompareOpNode:
		left, unknown, ok := v.evaluate(n.Left)
		if !ok {
			return nil, unknown, false
		}
		right, unknown, ok := v.evaluate(n.Right)
		if !ok {
			return nil, unknown, false
		}
		return v.compare(n.Kind, left, right), "", true
	case *actionlint.FuncCallNode:
		return v.call(n)
	default:
		return nil, "", false
	}
}

func (v values) pathOf(node actionlint.ExprNode) ([]string, string, bool) {
	switch n := node.(type) {
	case *actionlint.VariableNode:
		return []string{n.Name}, "", true
	case *actionlint.ObjectDerefNode:
		path, unknown, ok := v.pathOf(n.Receiver)
		if !ok {
			return nil, unknown, false
		}
		return append(path, n.Property), "", true
	case *actionlint.IndexAccessNode:
		path, unknown, ok := v.pathOf(n.Operand)
		if !ok {
			return nil, unknown, false
		}
		index, unknown, ok := v.evaluate(n.Index)
		if !ok {
			return nil, unknown, false
		}
		return append(path, strings.ToLower(v.textOf(index))), "", true
	default:
		return nil, "", false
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

func (v values) call(call *actionlint.FuncCallNode) (any, string, bool) {
	var function func(arguments []any) (any, bool)
	switch strings.ToLower(call.Callee) {
	case "format":
		function = v.format
	case "contains":
		function = func(arguments []any) (any, bool) { return v.search(arguments, strings.Contains) }
	case "startswith":
		function = func(arguments []any) (any, bool) { return v.search(arguments, strings.HasPrefix) }
	case "endswith":
		function = func(arguments []any) (any, bool) { return v.search(arguments, strings.HasSuffix) }
	default:
		return nil, "", false
	}
	var arguments []any
	for _, node := range call.Args {
		argument, unknown, ok := v.evaluate(node)
		if !ok {
			return nil, unknown, false
		}
		arguments = append(arguments, argument)
	}
	result, ok := function(arguments)
	return result, "", ok
}

func (v values) format(arguments []any) (any, bool) {
	if len(arguments) == 0 {
		return nil, false
	}
	pattern := v.textOf(arguments[0])
	var text strings.Builder
	for i := 0; i < len(pattern); i++ {
		switch {
		case strings.HasPrefix(pattern[i:], "{{"), strings.HasPrefix(pattern[i:], "}}"):
			text.WriteByte(pattern[i])
			i++
		case pattern[i] == '{':
			end := strings.IndexByte(pattern[i:], '}')
			if end == -1 {
				return nil, false
			}
			place, err := strconv.ParseUint(pattern[i+1:i+end], 10, 0)
			if err != nil || place >= uint64(len(arguments)-1) {
				return nil, false
			}
			text.WriteString(v.textOf(arguments[place+1]))
			i += end
		case pattern[i] == '}':
			return nil, false
		default:
			text.WriteByte(pattern[i])
		}
		if text.Len() > maxTextLength {
			return nil, false
		}
	}
	return text.String(), true
}

func (v values) search(arguments []any, found func(text string, part string) bool) (any, bool) {
	if len(arguments) != 2 {
		return nil, false
	}
	return found(strings.ToUpper(v.textOf(arguments[0])), strings.ToUpper(v.textOf(arguments[1]))), true
}

func (v values) compare(kind actionlint.CompareOpNodeKind, left any, right any) bool {
	leftText, leftIsText := left.(string)
	rightText, rightIsText := right.(string)
	if leftIsText && rightIsText {
		return v.trueFor(kind, strings.Compare(strings.ToUpper(leftText), strings.ToUpper(rightText)))
	}
	leftNumber, rightNumber := v.numberOf(left), v.numberOf(right)
	if math.IsNaN(leftNumber) || math.IsNaN(rightNumber) {
		return kind == actionlint.CompareOpNodeKindNotEq
	}
	return v.trueFor(kind, cmp.Compare(leftNumber, rightNumber))
}

func (v values) trueFor(kind actionlint.CompareOpNodeKind, order int) bool {
	switch kind {
	case actionlint.CompareOpNodeKindLess:
		return order < 0
	case actionlint.CompareOpNodeKindLessEq:
		return order <= 0
	case actionlint.CompareOpNodeKindGreater:
		return order > 0
	case actionlint.CompareOpNodeKindGreaterEq:
		return order >= 0
	case actionlint.CompareOpNodeKindEq:
		return order == 0
	default:
		return order != 0
	}
}

func (v values) truthy(value any) bool {
	switch value := value.(type) {
	case bool:
		return value
	case float64:
		return value != 0
	case string:
		return value != ""
	default:
		return false
	}
}

func (v values) numberOf(value any) float64 {
	switch value := value.(type) {
	case bool:
		if value {
			return 1
		}
		return 0
	case float64:
		return value
	case string:
		text := strings.TrimSpace(value)
		if text == "" {
			return 0
		}
		number, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return math.NaN()
		}
		return number
	default:
		return 0
	}
}

func (v values) textOf(value any) string {
	switch value := value.(type) {
	case string:
		return value
	case bool:
		return strconv.FormatBool(value)
	case float64:
		return strings.ToUpper(strconv.FormatFloat(value, 'g', 15, 64))
	default:
		return ""
	}
}
