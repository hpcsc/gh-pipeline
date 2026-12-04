package pipeline

import (
	"cmp"
	"slices"
	"strings"
)

type Environment struct {
	Name         string
	MatrixValues string
	Live         *Deployment
	Newer        *Deployment
	LiveBefore   *Deployment
	Deployments  []Deployment
}

func Environments(deployments []Deployment) []Environment {
	newestFirst := slices.SortedFunc(slices.Values(deployments), func(a, b Deployment) int {
		return cmp.Or(
			cmp.Compare(a.EnvironmentKey(), b.EnvironmentKey()),
			cmp.Compare(strings.ToLower(a.MatrixValues), strings.ToLower(b.MatrixValues)),
			cmp.Compare(a.MatrixValues, b.MatrixValues),
			cmp.Compare(b.ID, a.ID),
		)
	})

	var environments []Environment
	for _, ofOneEnvironment := range groupsOf(newestFirst, Deployment.EnvironmentKey) {
		environments = append(environments, environmentsOf(ofOneEnvironment)...)
	}
	return environments
}

func (e Environment) NameWithMatrixValues() string {
	if e.MatrixValues == "" {
		return e.Name
	}
	return e.Name + " · " + e.MatrixValues
}

func (e Environment) nameKey() string {
	// GitHub matches the names of environments with no regard to case
	return strings.ToLower(e.Name)
}

func environmentsOf(ofOneEnvironment []Deployment) []Environment {
	read := slices.DeleteFunc(slices.Clone(ofOneEnvironment), func(d Deployment) bool { return d.JobToRead })
	if len(read) == 0 {
		return nil
	}
	newest := slices.MaxFunc(read, func(a, b Deployment) int { return cmp.Compare(a.ID, b.ID) })
	var environments []Environment
	for _, newestFirst := range groupsOf(read, func(d Deployment) string { return d.MatrixValues }) {
		matrixValues := newestFirst[0].MatrixValues
		succeededElsewhere := slices.ContainsFunc(ofOneEnvironment, func(d Deployment) bool {
			return (d.JobToRead || d.MatrixValues != matrixValues) && d.succeeded()
		})
		environments = append(environments, environmentOf(newest.Environment, newestFirst, succeededElsewhere))
	}
	return environments
}

func environmentOf(name string, newestFirst []Deployment, succeededElsewhere bool) Environment {
	environment := Environment{Name: name, MatrixValues: newestFirst[0].MatrixValues, Deployments: newestFirst}
	live := slices.IndexFunc(newestFirst, func(d Deployment) bool {
		// GitHub marks a successful deployment inactive when another deployment of its environment succeeds
		return d.succeeded() || succeededElsewhere && d.inactive()
	})
	if live >= 0 {
		environment.Live = &newestFirst[live]
		older := newestFirst[live+1:]
		if before := slices.IndexFunc(older, Deployment.WasLive); before >= 0 {
			environment.LiveBefore = &older[before]
		}
	}
	if _, hasState := newestFirst[0].State(); hasState && live != 0 {
		environment.Newer = &newestFirst[0]
	}
	return environment
}

func groupsOf(sorted []Deployment, key func(Deployment) string) [][]Deployment {
	var groups [][]Deployment
	start := 0
	for i := range sorted {
		if i+1 == len(sorted) || key(sorted[i+1]) != key(sorted[i]) {
			groups = append(groups, sorted[start:i+1])
			start = i + 1
		}
	}
	return groups
}
