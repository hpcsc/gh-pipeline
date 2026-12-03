package view

type shownConcurrencyGroup struct {
	Name        string
	Holder      *shownGroupRun
	Replacement *shownGroupRun
	WhyNoHolder string
}

func (g shownConcurrencyGroup) boxText() string {
	switch {
	case g.Replacement != nil:
		return "Replaced by a newer run"
	case g.Holder == nil:
		return "Waits for a concurrency group"
	}
	return "Waits for " + g.Name
}

type shownGroupRun struct {
	WorkflowName string
	RunID        int64
	JobName      string
	State        shownState
	ShortSHA     string
	HeadBranch   string
	Address      string
}
