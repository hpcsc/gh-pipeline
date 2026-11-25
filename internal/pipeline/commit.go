package pipeline

type Commit struct {
	SHA     string
	Subject string
}

func (c Commit) ShortSHA() string {
	return c.SHA[:min(7, len(c.SHA))]
}
