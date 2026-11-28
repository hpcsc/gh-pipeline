package pipeline

import (
	"cmp"
	"slices"
)

type Environment struct {
	Name  string
	Live  *Deployment
	Newer *Deployment
}

func Environments(deployments []Deployment) []Environment {
	newestFirst := slices.SortedFunc(slices.Values(deployments), func(a, b Deployment) int {
		return cmp.Or(cmp.Compare(a.EnvironmentKey(), b.EnvironmentKey()), cmp.Compare(b.ID, a.ID))
	})

	var environments []Environment
	start := 0
	for i := range newestFirst {
		if i+1 == len(newestFirst) || newestFirst[i+1].EnvironmentKey() != newestFirst[i].EnvironmentKey() {
			environments = append(environments, environmentOf(newestFirst[start:i+1]))
			start = i + 1
		}
	}
	return environments
}

func environmentOf(newestFirst []Deployment) Environment {
	environment := Environment{Name: newestFirst[0].Environment}
	live := slices.IndexFunc(newestFirst, Deployment.succeeded)
	if live >= 0 {
		environment.Live = &newestFirst[live]
	}
	if _, hasState := newestFirst[0].State(); hasState && live != 0 {
		environment.Newer = &newestFirst[0]
	}
	return environment
}
