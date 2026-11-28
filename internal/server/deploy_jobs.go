package server

import (
	"context"
	"errors"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
	"github.com/hpcsc/gh-pipeline/internal/store"
)

const deployJobsToRead = 50

type deployJobs struct {
	config Config
	store  *store.Store
}

func newDeployJobs(config Config, store *store.Store) *deployJobs {
	return &deployJobs{config: config, store: store}
}

func (d *deployJobs) toRead(ctx context.Context, repository github.Repository) ([]pipeline.Deployment, error) {
	newestFirst, err := d.store.Deployments(ctx, repository.ID)
	if err != nil {
		return nil, err
	}
	var toRead []pipeline.Deployment
	for _, deployment := range newestFirst {
		if deployment.JobToRead {
			toRead = append(toRead, deployment)
		}
	}
	if leftOut := toRead[min(len(toRead), deployJobsToRead):]; len(leftOut) > 0 {
		d.config.Log.Warn("the board reads the deploy jobs of only some deployments of a repository: the newest first", "repository", repository.FullName(), "read", deployJobsToRead, "left_out", len(leftOut))
		toRead = toRead[:deployJobsToRead]
	}
	return toRead, nil
}

func (d *deployJobs) keep(ctx context.Context, client *github.Client, repositoryID int64, deployments []pipeline.Deployment) (readErr, err error) {
	filesOfRuns := map[int64]github.WorkflowFiles{}
	for _, deployment := range deployments {
		job, found, readErr := client.Job(ctx, deployment.JobID)
		if readErr != nil {
			return readErr, nil
		}
		var path string
		var file github.WorkflowFile
		if found {
			path, file, readErr, err = d.workflowFileOfRun(ctx, client, repositoryID, job.RunID, filesOfRuns)
			if readErr != nil || err != nil {
				return readErr, err
			}
		}
		if err := d.store.KeepDeployJob(ctx, repositoryID, deployment.ID, job, path, file); err != nil {
			return nil, err
		}
	}
	return nil, nil
}

func (d *deployJobs) workflowFileOfRun(ctx context.Context, client *github.Client, repositoryID, runID int64, readInThisKeep map[int64]github.WorkflowFiles) (path string, file github.WorkflowFile, readErr, err error) {
	path, file, held, err := d.store.WorkflowFileOfRun(ctx, repositoryID, runID)
	if err != nil || held {
		return path, file, nil, err
	}

	files, readBefore := readInThisKeep[runID]
	if !readBefore {
		if files, readErr = d.readWorkflowFileOfRun(ctx, client, runID); readErr != nil {
			return "", github.WorkflowFile{}, readErr, nil
		}
		readInThisKeep[runID] = files
	}
	for path, file := range files {
		return path, file, nil, nil
	}
	return "", github.WorkflowFile{}, nil, nil
}

func (d *deployJobs) readWorkflowFileOfRun(ctx context.Context, client *github.Client, runID int64) (github.WorkflowFiles, error) {
	run, _, err := client.RunIfChanged(ctx, runID, "")
	if errors.Is(err, github.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return client.WorkflowFiles(ctx, run.HeadSHA, []string{run.Run.WorkflowPath})
}
