package view

type shownConcurrencyGroup struct {
	Name        string
	Holder      *shownHolder
	WhyNoHolder string
}

func (g shownConcurrencyGroup) boxText() string {
	if g.Holder == nil {
		return "Waits for a concurrency group"
	}
	return "Waits for " + g.Name
}

type shownHolder struct {
	WorkflowName   string
	ID             int64
	JobName        string
	State          shownState
	ShortSHA       string
	HeadBranch     string
	DetailsAddress string
}
