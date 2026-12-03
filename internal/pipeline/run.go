package pipeline

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

var upstreamRunInRunName = regexp.MustCompile(`after run (\d+)`)

var otherRunEvents = []string{"issue_comment", "pull_request_review", "pull_request_review_comment", "schedule", "dynamic"}

const maxEndAfterReplacementCreated = time.Minute

type Rule string

const (
	EndedLast      Rule = "ended last"
	EarlierAttempt Rule = "earlier attempt"
	NamedInRunName Rule = "named in run name"
)

type Run struct {
	ID                int64
	WorkflowName      string
	RunName           string
	WorkflowPath      string
	Event             string
	HeadBranch        string
	Actor             string
	Status            string
	Conclusion        string
	Attempt           int
	URL               string
	CreatedAt         time.Time
	StartedAt         time.Time
	EndedAt           time.Time
	Jobs              []Job
	Approvals         []Approval
	JobAnnotations    []JobAnnotations
	UpstreamWorkflows []string
	Rule              Rule
	Downstream        []Run
	ConcurrencyGroup  *ConcurrencyGroup
}

func (r Run) CompareCreation(other Run) int {
	return cmp.Or(r.CreatedAt.Compare(other.CreatedAt), cmp.Compare(r.ID, other.ID))
}

func (r Run) RunTime(now time.Time) (time.Duration, bool) {
	switch {
	case r.Status == "completed":
		return r.EndedAt.Sub(r.StartedAt), true
	case r.started():
		return now.Sub(r.StartedAt), true
	default:
		return 0, false
	}
}

func (r Run) State() State {
	return newState(r.Conclusion, r.started())
}

func (r Run) started() bool {
	return r.Status == "in_progress" || r.hasStartedJob()
}

func (r Run) hasStartedJob() bool {
	return slices.ContainsFunc(r.Jobs, Job.started)
}

func (r Run) JobGroups() []JobGroup {
	var groups []JobGroup
	groupOfKey := map[string]int{}
	for _, job := range r.Jobs {
		if job.YAMLJob != nil {
			if i, found := groupOfKey[job.YAMLJob.Key]; found {
				groups[i].Jobs = append(groups[i].Jobs, job)
				continue
			}
			groupOfKey[job.YAMLJob.Key] = len(groups)
		}
		groups = append(groups, JobGroup{YAMLJob: job.YAMLJob, Jobs: []Job{job}})
	}

	stageOfGroup := map[int]int{}
	for i := range groups {
		groups[i].Stage = r.stageOf(i, groups, groupOfKey, stageOfGroup)
	}
	return groups
}

func (r Run) stageOf(i int, groups []JobGroup, groupOfKey map[string]int, stageOfGroup map[int]int) int {
	if stage, known := stageOfGroup[i]; known {
		return stage
	}
	stageOfGroup[i] = 1
	stage := 1
	for _, need := range groups[i].Needs() {
		if needed, found := groupOfKey[need]; found {
			stage = max(stage, r.stageOf(needed, groups, groupOfKey, stageOfGroup)+1)
		}
	}
	stageOfGroup[i] = stage
	return stage
}

func (r Run) Skipped() bool {
	return r.Conclusion == "skipped"
}

func (r Run) Manual() bool {
	return r.Event == "workflow_dispatch"
}

func (r Run) HasOtherRunEvent() bool {
	return slices.Contains(otherRunEvents, r.Event)
}

func (r Run) StartedByAnotherRun() bool {
	return r.Event == "workflow_run"
}

func (r Run) WaitsForConcurrencyGroup() bool {
	return r.Status == "pending"
}

func (r Run) upstreamRunIDInRunName() (int64, bool) {
	match := upstreamRunInRunName.FindStringSubmatch(r.RunName)
	if match == nil {
		return 0, false
	}
	id, err := strconv.ParseInt(match[1], 10, 64)
	return id, err == nil
}

func (r Run) UpstreamWaitTime(upstream Run) (time.Duration, bool) {
	if upstream.Status != "completed" || upstream.EndedAt.After(r.CreatedAt) {
		return 0, false
	}
	return r.CreatedAt.Sub(upstream.EndedAt), true
}

func (r Run) UpstreamNotFound() bool {
	return r.StartedByAnotherRun() && r.Rule == ""
}

func (r Run) HolderAmong(runs []Run) (Holder, bool) {
	return r.holderAmong(r.ConcurrencyGroup, runs, func(candidate Holder) bool {
		return candidate.Run.ID != r.ID
	})
}

func (r Run) HolderOfJobAmong(job Job, runs []Run) (Holder, bool) {
	return r.holderAmong(job.ConcurrencyGroup, runs, func(candidate Holder) bool {
		if candidate.Job == nil {
			return candidate.Run.ID != r.ID
		}
		return candidate.Job.ID != job.ID
	})
}

func (r Run) holderAmong(group *ConcurrencyGroup, runs []Run, isOther func(Holder) bool) (Holder, bool) {
	if group == nil || group.Name == "" {
		return Holder{}, false
	}
	var holders []Holder
	for _, run := range runs {
		for _, candidate := range run.holderCandidates() {
			if isOther(candidate) && candidate.holds(*group) {
				holders = append(holders, candidate)
			}
		}
	}
	if len(holders) == 0 {
		return Holder{}, false
	}
	return slices.MaxFunc(holders, Holder.compareCreation), true
}

func (r Run) holderCandidates() []Holder {
	candidates := []Holder{{Run: r}}
	for _, job := range r.Jobs {
		candidates = append(candidates, Holder{Run: r, Job: &job})
	}
	return candidates
}

func (r Run) ReplacementSpan() (from, to time.Time, canBeReplaced bool) {
	if !r.cancelledWithNoJob() || r.ConcurrencyGroup == nil || r.ConcurrencyGroup.Name == "" {
		return time.Time{}, time.Time{}, false
	}
	from = r.EndedAt.Add(-maxEndAfterReplacementCreated)
	if r.CreatedAt.After(from) {
		from = r.CreatedAt
	}
	return from, r.EndedAt, true
}

func (r Run) ReplacementAmong(runs []Run) (Run, bool) {
	from, to, canBeReplaced := r.ReplacementSpan()
	if !canBeReplaced {
		return Run{}, false
	}
	var replacements []Run
	for _, run := range runs {
		if run.ConcurrencyGroup != nil && strings.EqualFold(run.ConcurrencyGroup.Name, r.ConcurrencyGroup.Name) &&
			r.CompareCreation(run) < 0 && !run.CreatedAt.Before(from) && !run.CreatedAt.After(to) {
			replacements = append(replacements, run)
		}
	}
	if len(replacements) == 0 {
		return Run{}, false
	}
	return slices.MinFunc(replacements, Run.CompareCreation), true
}

func (r Run) cancelledWithNoJob() bool {
	return r.Status == "completed" && r.Conclusion == "cancelled" && len(r.Jobs) == 0
}

func (r Run) JobURL(job Job) string {
	return r.URL + "/job/" + strconv.FormatInt(job.ID, 10)
}

func (r Run) StepURL(job Job, step Step) string {
	return r.JobURL(job) + "#step:" + strconv.Itoa(step.Number) + ":1"
}

func (r Run) AnnotationsOf(job Job) (JobAnnotations, bool) {
	for _, held := range r.JobAnnotations {
		if held.JobID != job.ID {
			continue
		}
		held.Annotations = slices.Clone(held.Annotations)
		for i := range held.Annotations {
			if held.Annotations[i].Path == "" {
				held.Annotations[i].URL = r.JobURL(job)
			}
		}
		return held, true
	}
	return JobAnnotations{}, false
}

func (r Run) ApprovalOf(job Job) (Approval, bool) {
	environmentKey := Environment{Name: job.Environment}.nameKey()
	for _, approval := range r.Approvals {
		if approval.EnvironmentKey() == environmentKey {
			return approval, true
		}
	}
	return Approval{}, false
}

func (r Run) JobEndedWithNoApproval(job Job) bool {
	approval, found := r.ApprovalOf(job)
	return found && job.endedWithNoApproval(approval)
}

func (r Run) ApprovalWaitTimeOf(job Job, now time.Time) (time.Duration, bool) {
	approval, found := r.ApprovalOf(job)
	if !found && !job.WaitsForApproval() {
		return 0, false
	}
	return job.approvalWaitTime(approval, now)
}

func (r Run) RunnerWaitTimeOf(job Job, now time.Time) (time.Duration, bool) {
	approval, found := r.ApprovalOf(job)
	if !found && !job.WaitsForApproval() {
		return job.WaitTime(now)
	}
	return job.runnerWaitTime(approval, now)
}
