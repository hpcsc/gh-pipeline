//go:build unit

package github_test

import (
	"testing"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/stretchr/testify/require"
)

func TestRepository(t *testing.T) {
	payments := github.Repository{ID: 718302541, InstallationID: 52817394, Owner: "octo-org", Name: "payments"}

	t.Run("named", func(t *testing.T) {
		t.Run("a repository has its owner and its name with no regard to case, as GitHub matches them", func(t *testing.T) {
			require.True(t, payments.Named("octo-org", "payments"))
			require.True(t, payments.Named("Octo-Org", "PAYMENTS"))
		})

		t.Run("a repository does not have the name of another repository of its owner, or its own name under another owner", func(t *testing.T) {
			require.False(t, payments.Named("octo-org", "ledger"))
			require.False(t, payments.Named("octocat", "payments"))
		})
	})
}
