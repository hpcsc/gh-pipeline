package pipeline

type Annotation struct {
	Message string
	Path    string
	Line    int
	URL     string
}

type JobAnnotations struct {
	JobID       int64
	Annotations []Annotation
	More        int
}
