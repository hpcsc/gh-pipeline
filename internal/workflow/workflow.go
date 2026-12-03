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

var (
	expression      = regexp.MustCompile(`\$\{\{.*?\}\}`)
	inputExpression = regexp.MustCompile(`(?i)^\$\{\{\s*inputs\.([a-z_][a-z0-9_-]*)\s*\}\}$`)
)

type Workflow struct {
	UpstreamWorkflows        []string
	name                     string
	concurrency              string
	pushTriggerNamesOnlyTags bool
	declarations             []declaration
}

func Parse(content []byte) (Workflow, error) {
	parsed, errs := actionlint.Parse(content)
	if parsed == nil {
		return Workflow{}, fmt.Errorf("the workflow file is not YAML: %v", errs)
	}

	var w Workflow
	if parsed.Name != nil {
		w.name = parsed.Name.Value
	}
	if parsed.Concurrency != nil && parsed.Concurrency.Group != nil {
		w.concurrency = parsed.Concurrency.Group.Value
	}
	for _, event := range parsed.On {
		webhook, ok := event.(*actionlint.WebhookEvent)
		if !ok {
			continue
		}
		switch webhook.EventName() {
		case "workflow_run":
			for _, name := range webhook.Workflows {
				w.UpstreamWorkflows = append(w.UpstreamWorkflows, name.Value)
			}
		case "push":
			w.pushTriggerNamesOnlyTags = (webhook.Tags != nil || webhook.TagsIgnore != nil) && webhook.Branches == nil && webhook.BranchesIgnore == nil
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
	d, matched, found := w.declarationMatching(jobName)
	return d.YAMLJob, matched.matrixValues, found
}

func (w Workflow) EnvironmentOf(jobName string) string {
	d, _, _ := w.declarationMatching(jobName)
	return d.environment
}

func (w Workflow) Uses() []string {
	var uses []string
	for _, d := range w.declarations {
		if d.uses != "" && !slices.Contains(uses, d.uses) {
			uses = append(uses, d.uses)
		}
	}
	return uses
}

func (w Workflow) EnvironmentOfCalledJob(jobName string, reusableWorkflows map[string]Workflow) string {
	caller, matched, _ := w.declarationMatching(jobName)
	reusable := reusableWorkflows[caller.uses]
	if matched.calledName != "" {
		called, _, _ := reusable.declarationMatching(matched.calledName)
		return called.environmentWhenCalledBy(caller)
	}
	for _, called := range reusable.declarations {
		if environment := called.environmentWhenCalledBy(caller); environment != "" {
			return environment
		}
	}
	return ""
}

func (w Workflow) ConcurrencyGroupOf(run pipeline.Run, repository string, sha string) *pipeline.ConcurrencyGroup {
	if w.concurrency == "" {
		return nil
	}
	group := newValues(w, run, repository, sha).groupOf(w.concurrency)
	return &group
}

func (w Workflow) ConcurrencyGroupOfJob(jobName string, run pipeline.Run, repository string, sha string) *pipeline.ConcurrencyGroup {
	d, matched, _ := w.declarationMatching(jobName)
	if d.concurrency == "" || matched.calledName != "" {
		return nil
	}
	group := newValues(w, run, repository, sha).withJob(d.Key).groupOf(d.concurrency)
	return &group
}

func (w Workflow) GiveConcurrencyGroups(run pipeline.Run, repository string, sha string) pipeline.Run {
	run.ConcurrencyGroup = w.ConcurrencyGroupOf(run, repository, sha)
	run.Jobs = slices.Clone(run.Jobs)
	for i, job := range run.Jobs {
		run.Jobs[i].ConcurrencyGroup = w.ConcurrencyGroupOfJob(job.Name, run, repository, sha)
	}
	return run
}

func (w Workflow) declarationMatching(jobName string) (declaration, nameMatch, bool) {
	for _, d := range w.declarations {
		if matched, found := d.pattern.match(jobName); found {
			return d, matched, true
		}
	}
	return declaration{}, nameMatch{}, false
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
	w.declarations = append(w.declarations, newDeclaration(yamlJob, rawName, jobInFile))
}

type declaration struct {
	pipeline.YAMLJob
	environment      string
	environmentInput string
	concurrency      string
	uses             string
	with             map[string]string
	pattern          jobPattern
}

func newDeclaration(yamlJob pipeline.YAMLJob, rawName string, jobInFile *actionlint.Job) declaration {
	d := declaration{YAMLJob: yamlJob, pattern: newJobPattern(rawName, jobInFile)}
	if jobInFile.Concurrency != nil && jobInFile.Concurrency.Group != nil {
		d.concurrency = jobInFile.Concurrency.Group.Value
	}
	if environment := jobInFile.Environment; environment != nil && environment.Name != nil {
		if groups := inputExpression.FindStringSubmatch(environment.Name.Value); groups != nil {
			d.environmentInput = strings.ToLower(groups[1])
		} else if !actionlint.ContainsExpression(environment.Name.Value) {
			d.environment = environment.Name.Value
		}
	}
	if call := jobInFile.WorkflowCall; call != nil {
		d.uses = call.Uses.Value
		d.with = map[string]string{}
		for name, input := range call.Inputs {
			d.with[name] = input.Value.Value
		}
	}
	return d
}

func (d declaration) environmentWhenCalledBy(caller declaration) string {
	if d.environmentInput == "" {
		return d.environment
	}
	if value := caller.with[d.environmentInput]; !actionlint.ContainsExpression(value) {
		return value
	}
	return ""
}

type nameMatch struct {
	matrixValues string
	calledName   string
}

type jobPattern struct {
	matrix bool
	forms  []*regexp.Regexp
}

func newJobPattern(rawName string, jobInFile *actionlint.Job) jobPattern {
	pattern := jobPattern{matrix: jobInFile.Strategy != nil && jobInFile.Strategy.Matrix != nil}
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

func (p jobPattern) match(jobName string) (nameMatch, bool) {
	for _, form := range p.forms {
		groups := form.FindStringSubmatch(jobName)
		if groups == nil {
			continue
		}
		var matched nameMatch
		var matrixValues []string
		for i, group := range form.SubexpNames()[1:] {
			value := groups[i+1]
			switch {
			case group == calledGroup:
				matched.calledName = value
			case p.matrix && !actionlint.ContainsExpression(value):
				matrixValues = append(matrixValues, value)
			}
		}
		matched.matrixValues = strings.Join(matrixValues, ", ")
		return matched, true
	}
	return nameMatch{}, false
}
