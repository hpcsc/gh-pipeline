//go:build unit

package server_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/store"
	"github.com/stretchr/testify/require"
)

func TestDeleter(t *testing.T) {
	t.Run("delete old", func(t *testing.T) {
		addRetry := pipeline.Commit{SHA: "3f2a1c9d4e5b6a7f8091a2b3c4d5e6f708192a3b", Subject: "Add a retry to the payment client"}

		t.Run("at start, the server deletes each run that GitHub created more than the days to keep runs before, with its jobs, and the newer runs and the commits stay", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				now := time.Now().UTC().Truncate(time.Second)
				opened := storeIn(t, dataFolder)
				installRepositories(t, opened, paymentsOfOctoOrg)
				require.NoError(t, opened.KeepCommit(context.Background(), paymentsOfOctoOrg.ID, addRetry, []pipeline.Run{ciRunAt(30433600, now.Add(-31*24*time.Hour)), ciRunAt(30433642, now.Add(-29*24*time.Hour))}, nil))
				log := &runningLog{}
				board := backfillingBoard(t, dataFolder, newFakeGitHub().httpClient(), log, 30)

				run(t, board)

				requireLogged(t, log, `level=INFO msg="the server deleted old runs and deliveries" runs=1 deliveries=0`)
				require.Equal(t, []pipeline.Run{ciRunAt(30433642, now.Add(-29*24*time.Hour))}, runsIn(t, opened, paymentsOfOctoOrg, addRetry.SHA))
				require.Equal(t, []pipeline.Commit{addRetry}, commitsIn(t, opened, paymentsOfOctoOrg))
			})
		})

		t.Run("the server deletes once at start, and not again at once", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				log := &runningLog{}
				board := backfillingBoard(t, dataFolder, newFakeGitHub().httpClient(), log, 90)
				run(t, board)
				requireLogged(t, log, `msg="the server deleted old runs and deliveries"`)

				require.Never(t, func() bool {
					return strings.Count(log.String(), `msg="the server deleted old runs and deliveries"`) > 1
				}, 2*time.Second, 50*time.Millisecond)
			})
		})

		t.Run("at start, the server deletes each delivery that it received more than 14 days before", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dataFolder := t.TempDir()
				opened := storeIn(t, dataFolder)
				for id, age := range map[string]time.Duration{"delivery-after-14-days": 14*24*time.Hour + 2*time.Hour, "delivery-before-14-days": 14*24*time.Hour - 2*time.Hour} {
					require.NoError(t, opened.KeepDelivery(context.Background(), github.Delivery{ID: id, Event: "ping", Payload: []byte(pingPayload)}, time.Now().Add(-age)))
					require.NoError(t, opened.MarkWorked(context.Background(), id))
				}
				log := &runningLog{}
				board := backfillingBoard(t, dataFolder, newFakeGitHub().httpClient(), log, 90)

				run(t, board)

				requireLogged(t, log, `level=INFO msg="the server deleted old runs and deliveries" runs=0 deliveries=1`)
				require.Equal(t, []string{"delivery-before-14-days"}, deliveriesIn(t, dataFolder))
			})
		})

		damages := map[string]string{
			"the runs":       `ALTER TABLE runs RENAME TO runs_aside`,
			"the deliveries": `ALTER TABLE deliveries RENAME TO deliveries_aside`,
		}
		for name, damage := range damages {
			t.Run("a store that cannot delete "+name+" writes an error to the log", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dataFolder := t.TempDir()
					log := &runningLog{}
					board := backfillingBoard(t, dataFolder, newFakeGitHub().httpClient(), log, 90)
					execute(t, asOperator(t, dataFolder), damage)

					run(t, board)

					requireLogged(t, log, `level=ERROR msg="the server cannot delete old runs and deliveries, and tries again within an hour"`)
					require.NotContains(t, log.String(), "the server deleted old runs and deliveries")
				})
			})
		}
	})
}

func installRepositories(t *testing.T, opened *store.Store, repositories ...github.Repository) {
	id := fmt.Sprintf("installed-%d", repositories[0].ID)
	require.NoError(t, opened.KeepDelivery(context.Background(), github.Delivery{ID: id, Event: "installation", Payload: []byte(`{}`)}, time.Now()))
	require.NoError(t, opened.MarkWorkedWith(context.Background(), id, github.InstallationChange{InstallationID: repositories[0].InstallationID, Account: repositories[0].Owner, Added: repositories}))
}

func deliveriesIn(t *testing.T, dataFolder string) []string {
	rows, err := asOperator(t, dataFolder).Query(`SELECT id FROM deliveries ORDER BY sequence`)
	require.NoError(t, err)
	var ids []string
	for rows.Next() {
		var id string
		require.NoError(t, rows.Scan(&id))
		ids = append(ids, id)
	}
	require.NoError(t, rows.Err())
	return ids
}
