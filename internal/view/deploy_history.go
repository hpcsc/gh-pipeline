package view

type shownDeployHistory struct {
	RowName     string
	Message     string
	Deployments []shownDeployment
	OldestAt    shownTime
}

type shownDeployment struct {
	DeployedAt    shownTime
	ShortSHA      string
	CommitAddress string
	Subject       string
	Result        string
	ResultClass   string
	Live          bool
	LiveBefore    bool
	WorkflowName  string
	RunAddress    string
}
