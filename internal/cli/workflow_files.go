package cli

import (
	"context"

	"github.com/hpcsc/gh-pipeline/internal/github"
	"github.com/hpcsc/gh-pipeline/internal/pipeline"
)

func runsWithWorkflowFiles(ctx context.Context, client *github.Client, sha string, runs []pipeline.Run) ([]pipeline.Run, error) {
	var paths []string
	for _, run := range runs {
		paths = append(paths, run.WorkflowPath)
	}
	files, err := client.WorkflowFiles(ctx, sha, paths)
	if err != nil {
		return nil, err
	}
	reusableFiles, err := client.ReusableWorkflowFiles(ctx, sha, files.Uses())
	if err != nil {
		return nil, err
	}
	return reusableFiles.GiveEnvironments(files, files.GiveYAMLJobs(files.GiveUpstreamWorkflows(runs))), nil
}
