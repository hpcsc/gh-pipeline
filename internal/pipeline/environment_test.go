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

	t.Run("environments", func(t *testing.T) {
		t.Run("the live deployment is the newest deployment whose status is success, also when older deployments keep the status success", func(t *testing.T) {
			first := deployment(1801, "production", "success", morning)
			second := deployment(1802, "production", "success", morning.Add(time.Hour))
			third := deployment(1803, "production", "success", morning.Add(2*time.Hour))

			environments := pipeline.Environments([]pipeline.Deployment{second, third, first})

			require.Equal(t, []pipeline.Environment{{Name: "production", Live: &third}}, environments)
		})

		t.Run("a deployment that is inactive or that has no status is never the live deployment", func(t *testing.T) {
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
}
