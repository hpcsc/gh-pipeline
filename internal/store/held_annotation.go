package store

type heldAnnotation struct {
	Message string `json:"message"`
	Path    string `json:"path"`
	Line    int    `json:"line"`
	URL     string `json:"url"`
}
