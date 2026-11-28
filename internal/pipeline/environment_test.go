//go:build unit

package pipeline_test

import (
	"testing"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/stretchr/testify/require"
)

func TestEnvironment(t *testing.T) {
	morning := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)

	deployment := func(id int64, environment, status string, createdAt time.Time) pipeline.Deployment {
		return pipeline.Deployment{ID: id, Environment: environment, Status: status, CreatedAt: createdAt}
	}

	matrixDeployment := func(id int64, environment, matrixValues, status string) pipeline.Deployment {
		return pipeline.Deployment{ID: id, Environment: environment, MatrixValues: matrixValues, Status: status, CreatedAt: morning}
	}

	t.Run("environments", func(t *testing.T) {
		t.Run("three deploy jobs of one environment with the matrix values api, emails and invoices give three rows, each with its own live deployment and its own newer deployment", func(t *testing.T) {
			apiLive := matrixDeployment(1801, "workers", "api", "success")
			emailsLive := matrixDeployment(1802, "workers", "emails", "success")
			invoicesLive := matrixDeployment(1803, "workers", "invoices", "success")
			emailsNewer := matrixDeployment(1804, "workers", "emails", "failure")
			invoicesNewer := matrixDeployment(1805, "workers", "invoices", "queued")
			apiNewer := matrixDeployment(1806, "workers", "api", "in_progress")

			environments := pipeline.Environments([]pipeline.Deployment{invoicesNewer, apiLive, emailsNewer, invoicesLive, apiNewer, emailsLive})

			require.Equal(t, []pipeline.Environment{
				{Name: "workers", MatrixValues: "api", Live: &apiLive, Newer: &apiNewer},
				{Name: "workers", MatrixValues: "emails", Live: &emailsLive, Newer: &emailsNewer},
				{Name: "workers", MatrixValues: "invoices", Live: &invoicesLive, Newer: &invoicesNewer},
			}, environments)
		})

		t.Run("a deployment with no matrix values counts in the row of its environment with no matrix values, also when the environment has rows of matrix values", func(t *testing.T) {
			noMatrixValuesLive := matrixDeployment(1801, "workers", "", "success")
			apiLive := matrixDeployment(1802, "workers", "api", "success")
			noMatrixValuesNewer := matrixDeployment(1803, "workers", "", "in_progress")

			environments := pipeline.Environments([]pipeline.Deployment{apiLive, noMatrixValuesNewer, noMatrixValuesLive})

			require.Equal(t, []pipeline.Environment{
				{Name: "workers", Live: &noMatrixValuesLive, Newer: &noMatrixValuesNewer},
				{Name: "workers", MatrixValues: "api", Live: &apiLive},
			}, environments)
		})

		t.Run("two deployments of one environment with no matrix values share one row, also from two deploy jobs", func(t *testing.T) {
			live := pipeline.Deployment{ID: 1801, Environment: "production", Status: "success", JobID: 70001}
			failed := pipeline.Deployment{ID: 1802, Environment: "production", Status: "failure", JobID: 70002}

			environments := pipeline.Environments([]pipeline.Deployment{failed, live})

			require.Equal(t, []pipeline.Environment{{Name: "production", Live: &live, Newer: &failed}}, environments)
		})

		t.Run("two deployments with the same matrix values share one row, also from two deploy jobs", func(t *testing.T) {
			live := pipeline.Deployment{ID: 1801, Environment: "workers", MatrixValues: "invoices, eu", Status: "success", JobID: 70001}
			failed := pipeline.Deployment{ID: 1802, Environment: "workers", MatrixValues: "invoices, eu", Status: "failure", JobID: 70002}

			environments := pipeline.Environments([]pipeline.Deployment{live, failed})

			require.Equal(t, []pipeline.Environment{{Name: "workers", MatrixValues: "invoices, eu", Live: &live, Newer: &failed}}, environments)
		})

		t.Run("the matrix values API and api are two rows, each with only its own deployments", func(t *testing.T) {
			upperLive := matrixDeployment(1801, "workers", "API", "success")
			lowerLive := matrixDeployment(1802, "workers", "api", "success")
			upperNewer := matrixDeployment(1803, "workers", "API", "failure")
			lowerNewer := matrixDeployment(1804, "workers", "api", "in_progress")

			environments := pipeline.Environments([]pipeline.Deployment{lowerNewer, upperLive, upperNewer, lowerLive})

			require.Equal(t, []pipeline.Environment{
				{Name: "workers", MatrixValues: "API", Live: &upperLive, Newer: &upperNewer},
				{Name: "workers", MatrixValues: "api", Live: &lowerLive, Newer: &lowerNewer},
			}, environments)
		})

		t.Run("a deployment whose deploy job is to read is not the live deployment and not the newer deployment of any row", func(t *testing.T) {
			live := matrixDeployment(1801, "production", "", "success")
			succeededToRead := pipeline.Deployment{ID: 1802, Environment: "production", Status: "success", JobID: 70002, JobToRead: true}
			failedToRead := pipeline.Deployment{ID: 1803, Environment: "production", Status: "failure", JobID: 70003, JobToRead: true}

			environments := pipeline.Environments([]pipeline.Deployment{failedToRead, live, succeededToRead})

			require.Equal(t, []pipeline.Environment{{Name: "production", Live: &live}}, environments)
		})

		t.Run("an environment whose deployments all have their deploy job to read gives no row", func(t *testing.T) {
			production := matrixDeployment(1801, "production", "", "success")
			stagingToRead := pipeline.Deployment{ID: 1802, Environment: "staging", Status: "success", JobID: 70002, JobToRead: true}

			environments := pipeline.Environments([]pipeline.Deployment{stagingToRead, production})

			require.Equal(t, []pipeline.Environment{{Name: "production", Live: &production}}, environments)
		})

		t.Run("an inactive deployment is the live deployment of its row when it is the newest of the row with the status success or inactive, and another row of its environment holds a success", func(t *testing.T) {
			apiSucceeded := matrixDeployment(1801, "workers", "api", "success")
			emailsInactive := matrixDeployment(1802, "workers", "emails", "inactive")
			invoicesLive := matrixDeployment(1803, "workers", "invoices", "success")
			apiInactive := matrixDeployment(1804, "workers", "api", "inactive")
			apiFailed := matrixDeployment(1805, "workers", "api", "failure")

			environments := pipeline.Environments([]pipeline.Deployment{apiInactive, invoicesLive, apiFailed, emailsInactive, apiSucceeded})

			require.Equal(t, []pipeline.Environment{
				{Name: "workers", MatrixValues: "api", Live: &apiInactive, Newer: &apiFailed},
				{Name: "workers", MatrixValues: "emails", Live: &emailsInactive},
				{Name: "workers", MatrixValues: "invoices", Live: &invoicesLive},
			}, environments)
		})

		t.Run("an inactive deployment is not the live deployment of its row when only its own row holds a success", func(t *testing.T) {
			apiLive := matrixDeployment(1801, "workers", "api", "success")
			emailsFailed := matrixDeployment(1802, "workers", "emails", "failure")
			apiInactive := matrixDeployment(1803, "workers", "api", "inactive")

			environments := pipeline.Environments([]pipeline.Deployment{apiInactive, emailsFailed, apiLive})

			require.Equal(t, []pipeline.Environment{
				{Name: "workers", MatrixValues: "api", Live: &apiLive},
				{Name: "workers", MatrixValues: "emails", Newer: &emailsFailed},
			}, environments)
		})

		t.Run("while the newest success of an environment has its deploy job to read, an inactive deployment stays the live deployment of its row, also in an environment of one row", func(t *testing.T) {
			stagingInactive := matrixDeployment(1801, "staging", "", "inactive")
			succeededToRead := pipeline.Deployment{ID: 1802, Environment: "staging", Status: "success", JobID: 70002, JobToRead: true}

			environments := pipeline.Environments([]pipeline.Deployment{succeededToRead, stagingInactive})

			require.Equal(t, []pipeline.Environment{{Name: "staging", Live: &stagingInactive}}, environments)
		})

		t.Run("while the newest success of an environment has its deploy job to read, each row of matrix values keeps its inactive live deployment", func(t *testing.T) {
			apiInactive := matrixDeployment(1801, "workers", "api", "inactive")
			emailsInactive := matrixDeployment(1802, "workers", "emails", "inactive")
			succeededToRead := pipeline.Deployment{ID: 1803, Environment: "workers", Status: "success", JobID: 70003, JobToRead: true}

			environments := pipeline.Environments([]pipeline.Deployment{emailsInactive, succeededToRead, apiInactive})

			require.Equal(t, []pipeline.Environment{
				{Name: "workers", MatrixValues: "api", Live: &apiInactive},
				{Name: "workers", MatrixValues: "emails", Live: &emailsInactive},
			}, environments)
		})

		t.Run("a deployment whose deploy job is to read and that has not succeeded makes no inactive deployment live", func(t *testing.T) {
			stagingInactive := matrixDeployment(1801, "staging", "", "inactive")
			failedToRead := pipeline.Deployment{ID: 1802, Environment: "staging", Status: "failure", JobID: 70002, JobToRead: true}

			environments := pipeline.Environments([]pipeline.Deployment{failedToRead, stagingInactive})

			require.Equal(t, []pipeline.Environment{{Name: "staging"}}, environments)
		})

		t.Run("in an environment of one row with no success outside the row, an inactive deployment is not the live deployment, also when another environment holds a success", func(t *testing.T) {
			productionLive := matrixDeployment(1801, "production", "", "success")
			stagingLive := matrixDeployment(1802, "staging", "", "success")
			productionInactive := matrixDeployment(1803, "production", "", "inactive")

			environments := pipeline.Environments([]pipeline.Deployment{productionInactive, stagingLive, productionLive})

			require.Equal(t, []pipeline.Environment{
				{Name: "production", Live: &productionLive},
				{Name: "staging", Live: &stagingLive},
			}, environments)
		})

		t.Run("the rows of one environment take the name of the newest deployment of the environment", func(t *testing.T) {
			api := matrixDeployment(1801, "Workers", "api", "success")
			noMatrixValues := matrixDeployment(1802, "WORKERS", "", "success")
			emails := matrixDeployment(1803, "workers", "emails", "success")

			environments := pipeline.Environments([]pipeline.Deployment{noMatrixValues, emails, api})

			require.Equal(t, []pipeline.Environment{
				{Name: "workers", Live: &noMatrixValues},
				{Name: "workers", MatrixValues: "api", Live: &api},
				{Name: "workers", MatrixValues: "emails", Live: &emails},
			}, environments)
		})

		t.Run("the rows come sorted by the name of the environment with no regard to case, then the row with no matrix values, then by the matrix values with no regard to case", func(t *testing.T) {
			invoices := matrixDeployment(1801, "workers", "Invoices", "success")
			dev := matrixDeployment(1802, "Dev", "", "success")
			api := matrixDeployment(1803, "workers", "api", "success")
			noMatrixValues := matrixDeployment(1804, "workers", "", "success")
			emails := matrixDeployment(1805, "workers", "emails", "success")

			environments := pipeline.Environments([]pipeline.Deployment{emails, dev, invoices, noMatrixValues, api})

			require.Equal(t, []pipeline.Environment{
				{Name: "Dev", Live: &dev},
				{Name: "workers", Live: &noMatrixValues},
				{Name: "workers", MatrixValues: "api", Live: &api},
				{Name: "workers", MatrixValues: "emails", Live: &emails},
				{Name: "workers", MatrixValues: "Invoices", Live: &invoices},
			}, environments)
		})

		t.Run("a deployment of each row counts only for its own row", func(t *testing.T) {
			api := matrixDeployment(1801, "workers", "api", "success")
			emails := matrixDeployment(1802, "workers", "emails", "in_progress")

			environments := pipeline.Environments([]pipeline.Deployment{emails, api})

			require.Equal(t, []pipeline.Environment{
				{Name: "workers", MatrixValues: "api", Live: &api},
				{Name: "workers", MatrixValues: "emails", Newer: &emails},
			}, environments)
		})

		t.Run("the live deployment is the newest deployment whose status is success, also when older deployments keep the status success", func(t *testing.T) {
			first := deployment(1801, "production", "success", morning)
			second := deployment(1802, "production", "success", morning.Add(time.Hour))
			third := deployment(1803, "production", "success", morning.Add(2*time.Hour))

			environments := pipeline.Environments([]pipeline.Deployment{second, third, first})

			require.Equal(t, []pipeline.Environment{{Name: "production", Live: &third}}, environments)
		})

		t.Run("in an environment of one row with no success outside the row, a deployment that is inactive or that has no status is not the live deployment", func(t *testing.T) {
			for _, status := range []string{"inactive", ""} {
				t.Run(status, func(t *testing.T) {
					succeeded := deployment(1801, "production", "success", morning)
					newest := deployment(1802, "production", status, morning.Add(time.Hour))

					environments := pipeline.Environments([]pipeline.Deployment{newest, succeeded})

					require.Equal(t, []pipeline.Environment{{Name: "production", Live: &succeeded}}, environments)
				})
			}
		})

		t.Run("an environment whose deployments are inactive or have no status has no live deployment and no newer deployment", func(t *testing.T) {
			inactive := deployment(1801, "production", "inactive", morning)
			noStatus := deployment(1802, "production", "", morning.Add(time.Hour))

			environments := pipeline.Environments([]pipeline.Deployment{noStatus, inactive})

			require.Equal(t, []pipeline.Environment{{Name: "production"}}, environments)
		})

		t.Run("the newer deployment is the newest deployment after the live deployment, when it is in progress or failed", func(t *testing.T) {
			for _, status := range []string{"queued", "pending", "waiting", "in_progress", "failure", "error"} {
				t.Run(status, func(t *testing.T) {
					live := deployment(1801, "production", "success", morning)
					failed := deployment(1802, "production", "failure", morning.Add(time.Hour))
					newest := deployment(1803, "production", status, morning.Add(2*time.Hour))

					environments := pipeline.Environments([]pipeline.Deployment{failed, newest, live})

					require.Equal(t, []pipeline.Environment{{Name: "production", Live: &live, Newer: &newest}}, environments)
				})
			}
		})

		t.Run("an environment whose newest deployment is the live deployment has no newer deployment", func(t *testing.T) {
			failed := deployment(1801, "production", "failure", morning)
			live := deployment(1802, "production", "success", morning.Add(time.Hour))

			environments := pipeline.Environments([]pipeline.Deployment{live, failed})

			require.Equal(t, []pipeline.Environment{{Name: "production", Live: &live}}, environments)
		})

		t.Run("an environment with no live deployment has its newest deployment as the newer deployment", func(t *testing.T) {
			failed := deployment(1801, "production", "failure", morning)
			inProgress := deployment(1802, "production", "in_progress", morning.Add(time.Hour))

			environments := pipeline.Environments([]pipeline.Deployment{failed, inProgress})

			require.Equal(t, []pipeline.Environment{{Name: "production", Newer: &inProgress}}, environments)
		})

		t.Run("a newest deployment that is inactive or that has no status gives no newer deployment", func(t *testing.T) {
			for _, status := range []string{"inactive", ""} {
				t.Run(status, func(t *testing.T) {
					live := deployment(1801, "production", "success", morning)
					failed := deployment(1802, "production", "failure", morning.Add(time.Hour))
					newest := deployment(1803, "production", status, morning.Add(2*time.Hour))

					environments := pipeline.Environments([]pipeline.Deployment{newest, failed, live})

					require.Equal(t, []pipeline.Environment{{Name: "production", Live: &live}}, environments)
				})
			}
		})

		t.Run("of two deployments, the one with the greater ID is the newer, also when both have the same creation time or the greater ID has the earlier one", func(t *testing.T) {
			for name, newerCreatedAt := range map[string]time.Time{"the same creation time": morning, "an earlier creation time": morning.Add(-time.Hour)} {
				t.Run(name, func(t *testing.T) {
					older := deployment(1801, "production", "success", morning)
					newer := deployment(1802, "production", "success", newerCreatedAt)

					environments := pipeline.Environments([]pipeline.Deployment{older, newer})

					require.Equal(t, []pipeline.Environment{{Name: "production", Live: &newer}}, environments)
				})
			}
		})

		t.Run("the environments come sorted by name with no regard to case", func(t *testing.T) {
			dev := deployment(1801, "dev", "success", morning)
			staging := deployment(1802, "staging", "success", morning)
			production := deployment(1803, "Production", "success", morning)
			productionEU := deployment(1804, "prod_eu", "success", morning)

			environments := pipeline.Environments([]pipeline.Deployment{dev, staging, production, productionEU})

			require.Equal(t, []pipeline.Environment{
				{Name: "dev", Live: &dev},
				{Name: "prod_eu", Live: &productionEU},
				{Name: "Production", Live: &production},
				{Name: "staging", Live: &staging},
			}, environments)
		})

		t.Run("deployments whose environment names differ only in case are of one environment, which has the name of its newest deployment", func(t *testing.T) {
			live := deployment(1801, "Production", "success", morning)
			failed := deployment(1802, "PRODUCTION", "failure", morning.Add(time.Hour))
			newest := deployment(1803, "production", "in_progress", morning.Add(2*time.Hour))
			staging := deployment(1804, "staging", "success", morning.Add(3*time.Hour))

			environments := pipeline.Environments([]pipeline.Deployment{live, staging, failed, newest})

			require.Equal(t, []pipeline.Environment{
				{Name: "production", Live: &live, Newer: &newest},
				{Name: "staging", Live: &staging},
			}, environments)
		})

		t.Run("a deployment of each environment counts only for its own environment", func(t *testing.T) {
			production := deployment(1801, "production", "success", morning)
			staging := deployment(1802, "staging", "in_progress", morning.Add(time.Hour))

			environments := pipeline.Environments([]pipeline.Deployment{staging, production})

			require.Equal(t, []pipeline.Environment{
				{Name: "production", Live: &production},
				{Name: "staging", Newer: &staging},
			}, environments)
		})

		t.Run("no deployment gives no environment", func(t *testing.T) {
			require.Empty(t, pipeline.Environments(nil))
		})
	})

	t.Run("name with matrix values", func(t *testing.T) {
		t.Run("a row with matrix values is named by its environment, a middle dot and its matrix values as the name rule gives them", func(t *testing.T) {
			require.Equal(t, "workers · invoices, eu", pipeline.Environment{Name: "workers", MatrixValues: "invoices, eu"}.NameWithMatrixValues())
		})

		t.Run("a row with no matrix values is named by its environment alone", func(t *testing.T) {
			require.Equal(t, "workers", pipeline.Environment{Name: "workers"}.NameWithMatrixValues())
		})
	})
}
