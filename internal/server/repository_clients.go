package server

import "github.com/hpcsc/gh-pipeline/internal/github"

type repositoryClients interface {
	ForRepository(repository github.Repository) (*github.Client, error)
}
