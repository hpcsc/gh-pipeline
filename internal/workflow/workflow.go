package workflow

import (
	"cmp"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/rhysd/actionlint"
)

const (
	wildcard     = "(.+?)"
	calledGroup  = "called"
	maxWildcards = 10
)

var expression = regexp.MustCompile(`\$\{\{.*?\}\}`)

type Workflow struct {
	UpstreamWorkflows []string
	patterns          []jobPattern
}

func Parse(content []byte) (Workflow, error) {
	parsed, errs := actionlint.Parse(content)
	if parsed == nil {
		return Workflow{}, fmt.Errorf("the workflow file is not YAML: %v", errs)
	}

	var w Workflow
	for _, event := range parsed.On {
		if webhook, ok := event.(*actionlint.WebhookEvent); ok && webhook.EventName() == "workflow_run" {
			for _, name := range webhook.Workflows {
				w.UpstreamWorkflows = append(w.UpstreamWorkflows, name.Value)
			}
			break
		}
	}
	inFileOrder := func(a, b *actionlint.Job) int {
		return cmp.Or(cmp.Compare(a.Pos.Line, b.Pos.Line), cmp.Compare(a.Pos.Col, b.Pos.Col))
	}
	for _, jobInFile := range slices.SortedFunc(maps.Values(parsed.Jobs), inFileOrder) {
		w.add(jobInFile, parsed.Jobs)
	}
	return w, nil
}

func (w Workflow) YAMLJobOf(jobName string) (pipeline.YAMLJob, string, bool) {
	pattern, matrixValues, found := w.patternOf(jobName)
	return pattern.yamlJob, matrixValues, found
}

func (w Workflow) EnvironmentOf(jobName string) string {
	pattern, _, _ := w.patternOf(jobName)
	return pattern.environment
}

func (w Workflow) patternOf(jobName string) (jobPattern, string, bool) {
	for _, pattern := range w.patterns {
		if matrixValues, matched := pattern.match(jobName); matched {
			return pattern, matrixValues, true
		}
	}
	return jobPattern{}, "", false
}

func (w *Workflow) add(jobInFile *actionlint.Job, jobsByLowerKey map[string]*actionlint.Job) {
	rawName := jobInFile.ID.Value
	if jobInFile.Name != nil {
		rawName = jobInFile.Name.Value
	}

	yamlJob := pipeline.YAMLJob{Key: jobInFile.ID.Value, Name: strings.Join(strings.Fields(expression.ReplaceAllString(rawName, "")), " ")}
	if yamlJob.Name == "" {
		yamlJob.Name = yamlJob.Key
	}
	for _, need := range jobInFile.Needs {
		key := need.Value
		if needed, found := jobsByLowerKey[strings.ToLower(key)]; found {
			key = needed.ID.Value
		}
		if !slices.Contains(yamlJob.Needs, key) {
			yamlJob.Needs = append(yamlJob.Needs, key)
		}
	}
	w.patterns = append(w.patterns, newJobPattern(yamlJob, rawName, jobInFile))
}

type jobPattern struct {
	yamlJob     pipeline.YAMLJob
	matrix      bool
	environment string
	forms       []*regexp.Regexp
}

func newJobPattern(yamlJob pipeline.YAMLJob, rawName string, jobInFile *actionlint.Job) jobPattern {
	pattern := jobPattern{yamlJob: yamlJob, matrix: jobInFile.Strategy != nil && jobInFile.Strategy.Matrix != nil}
	if environment := jobInFile.Environment; environment != nil && environment.Name != nil && !actionlint.ContainsExpression(environment.Name.Value) {
		pattern.environment = environment.Name.Value
	}
	parts := expression.Split(rawName, -1)
	if len(parts)-1 > maxWildcards {
		return pattern
	}

	var literals []string
	for _, part := range parts {
		literals = append(literals, regexp.QuoteMeta(part))
	}
	forms := []string{strings.Join(literals, wildcard)}
	if pattern.matrix && len(literals) == 1 {
		forms = append(forms, forms[0]+` \((.+)\)`)
	}
	if jobInFile.WorkflowCall != nil {
		var called []string
		for _, form := range forms {
			called = append(called, form+` / (?P<`+calledGroup+`>.+)`)
		}
		forms = append(called, forms...)
	}
	for _, form := range forms {
		pattern.forms = append(pattern.forms, regexp.MustCompile("^"+form+"$"))
	}
	return pattern
}

func (p jobPattern) match(jobName string) (string, bool) {
	for _, form := range p.forms {
		groups := form.FindStringSubmatch(jobName)
		if groups == nil {
			continue
		}
		if !p.matrix {
			return "", true
		}
		var matrixValues []string
		for i, group := range form.SubexpNames()[1:] {
			if value := groups[i+1]; group != calledGroup && !actionlint.ContainsExpression(value) {
				matrixValues = append(matrixValues, value)
			}
		}
		return strings.Join(matrixValues, ", "), true
	}
	return "", false
}
