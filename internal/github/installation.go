package github

type Installation struct {
	ID           int64
	Account      string
	Suspended    bool
	Repositories []Repository
}
