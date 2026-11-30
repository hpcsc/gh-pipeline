package pipeline

type JobGroup struct {
	YAMLJob *YAMLJob
	Jobs    []Job
	Stage   int
}

func (g JobGroup) Needs() []string {
	if g.YAMLJob == nil {
		return nil
	}
	return g.YAMLJob.Needs
}
