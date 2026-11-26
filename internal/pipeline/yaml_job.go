package pipeline

type YAMLJob struct {
	Key   string
	Name  string
	Needs []string
}
