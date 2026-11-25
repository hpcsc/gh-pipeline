# Implementation learnings

## Run clerk mutants and clerk audit through mise exec
- Type: constraint
- Recorded: 2026-11-25
- Observed: task 1 — list-every-run-and-job-of-a-commit-in-the-terminal-commit-of-a-ref
- Learning: On this machine the shell exports GOROOT for Go 1.27.1, while mise gives go 1.27.4 on the PATH, so a Go build that clerk starts fails with 'compile: version go1.27.1 does not match go tool version go1.27.4'. clerk lets the shell variables win over mutants_env, so run 'mise exec -- clerk mutants' and 'mise exec -- clerk audit run'.
- Apply when: Running clerk mutants, clerk audit run, or any Go command that clerk starts, in gh-pipeline

## Test a command of internal/cli through the gh socket
- Type: pattern
- Recorded: 2026-11-25
- Observed: task 5 — list-every-run-and-job-of-a-commit-in-the-terminal-runs-of-the-commit
- Learning: go-gh reads its config one time for each process, so TestMain in internal/cli/root_test.go points GH_CONFIG_DIR at a config whose http_unix_socket is one fixed path, and each test starts its own fake GitHub on that socket with newFakeGitHub; useSession clears the gh variables and sets GH_PATH to a missing file. The fake matches an answer registered as path?name=value when the request has those values, else the path alone, so two reads of one path with different queries need the query; answerRuns serves testdata/runs.json and testdata/jobs/<run id>.json; readBody uses the absolute testdata path from TestMain, because tests change the directory.
- Apply when: Writing or changing a test of a gh pipeline command in internal/cli
## clerk mutants judges a mutant only with the tests of its package
- Type: constraint
- Recorded: 2026-11-25
- Observed: task 2,4 — list-every-run-and-job-of-a-commit-in-the-terminal-commit-of-a-ref
- Learning: A test through cli.Run does not kill a mutant in internal/github: clerk mutants runs only the tests of the package of the mutant, and reports the missing test of the caller apart as a caller gap. Each branch of github.Client needs a test in internal/github/client_test.go, and each message that the CLI prints needs a case in the refusal table of internal/cli/root_test.go.
- Apply when: Adding a read or an error branch to github.Client, or a new error that the CLI prints

## Plan a read of github.Client and its errors as one task
- Type: pattern
- Recorded: 2026-11-25
- Observed: task 1,2,4 — list-every-run-and-job-of-a-commit-in-the-terminal-commit-of-a-ref
- Learning: Every read and every error mapping of github.Client lands in internal/github/client.go and client_test.go, and the CLI tests of every command land in internal/cli/root_test.go. A breakdown that puts a read and its errors in two tasks makes both touch the same files, so an audit fix there can fold only into the last task that touched them (clerk fixup mark came back ambiguous twice).
- Apply when: Decomposing a story that adds a read to github.Client or a command to internal/cli

## A new GitHub dependency is not low certainty by itself
- Type: recurring-finding
- Recorded: 2026-11-25
- Observed: task 2 — list-every-run-and-job-of-a-commit-in-the-terminal-runs-of-the-commit
- Learning: Tasks rated low certainty only because they add go-github or go-gh, or read a list over many pages, went green in one attempt with a clean lint: go-github v93 takes options and an http.Client, go-gh gives the session client and a test seam through http_unix_socket, and go-github has a List...Iter method for each list endpoint that reads every page. Rate such a task by the GitHub behaviour it depends on, not by the import or the paging.
- Apply when: Assessing the certainty of a task that adds or first uses go-github or go-gh, or reads a GitHub list over many pages, in gh-pipeline
## Pass --integrate to the first clerk land
- Type: constraint
- Recorded: 2026-11-25
- Observed: list-every-run-and-job-of-a-commit-in-the-terminal-commit-of-a-ref
- Learning: With --integrate in the request, bare clerk land read only the repo settings (integrate_source: default), archived the breakdown, did not integrate, and moved the run to the learn step; clerk land --integrate then refused. Pass 'clerk land --integrate' on the first call, or set integrate in tasks/clerk.json.
- Apply when: Landing an implement run in gh-pipeline whose request says --integrate

## Name the GitHub edge cases of a derived link as criteria
- Type: pattern
- Recorded: 2026-11-25
- Observed: task 4 — list-every-run-and-job-of-a-commit-in-the-terminal-runs-of-the-commit
- Learning: The search for the newer commit of a push built green in one attempt, and then four audit rounds found runtime defects that no criterion named: a side branch merged with a merge commit, a compare with no common ancestor (404), the 1,000-run cap of a filtered list, a commit pushed alone with [skip ci], and a run with status waiting after a job ran. When gh-pipeline derives a link or a state that GitHub does not record, list these cases as acceptance criteria in the breakdown.
- Apply when: Decomposing a story in which gh-pipeline derives a link or a state from GitHub data, such as push membership, the upstream run or whether a run started

## GitHub answers of runs, compare and check suites, checked live
- Type: constraint
- Recorded: 2026-11-25
- Observed: show-which-run-started-which-runs-under-their-upstream-run
- Learning: Checked on the API in 2026-11: a list of workflow runs filtered by branch or created gives empty pages after 1,000 runs, and its total_count is not the real count; a compare without a page size lists the newest 250 commits, and with per_page its page 1 holds the oldest; the check suite of a push run gives before, the tip of the branch before the push; a run has the status waiting when a later job waits for an approval, so its status alone does not say that it has not started; a workflow_run run has the head_sha of its upstream run only when the upstream run is on the default branch: when a pull request run starts it, GitHub gives it head_branch main and the SHA of the newest commit of the default branch (facebook/react, run 45574414443), so a rule that links runs by SHA links it to a run of that commit; the path of a workflow_run run has no @ref suffix, and the contents endpoint reads it at the commit.
- Apply when: Reading workflow runs, a compare or check suites through internal/github, or planning a rule that links runs by their head_sha
## clerk fixup refuses new files and does not fold amend commits
- Type: constraint
- Recorded: 2026-11-25
- Observed: list-every-run-and-job-of-a-commit-in-the-terminal-runs-of-the-commit
- Learning: clerk fixup mark refuses a file that no commit in range touches, such as a new test data file: stage the new files with git add first, then mark the tracked files with --onto, and the fixup commit takes both. clerk fixup replay folds only fixup! commits: a reword made with git commit --fixup=reword:<sha> needs GIT_SEQUENCE_EDITOR=true git rebase --autosquash <base>. In zsh, write the paths out, because an unquoted variable reaches clerk as one argument.
- Apply when: Folding an audit fix that adds a file, or correcting the message of a task commit after its fixes, with clerk fixup

## Fold a fix that spans tasks onto the last commit, and name it there
- Type: pattern
- Recorded: 2026-11-25
- Observed: list-every-run-and-job-of-a-commit-in-the-terminal-runs-of-the-commit
- Learning: A fix that changes lines that several tasks added, such as a renamed test helper or a changed signature, conflicts when it folds onto the first of those tasks. Fold it onto the last commit that touched the file, and add a paragraph to that commit's message that names the fix; otherwise run-verifier warns that the history hides why the code changed.
- Apply when: An audit fix in gh-pipeline touches lines of more than one task commit in one file

## The gh session on this machine cannot read hpcsc/gh-pipeline
- Type: constraint
- Recorded: 2026-11-25
- Observed: show-which-run-started-which-runs-under-their-upstream-run
- Learning: task cli -- main in this clone fails with 'the repository hpcsc/gh-pipeline on github.com does not exist, or the token cannot read it', because the gh account of this machine has no access to the repository. A manual check of runs and jobs works with go run ./cmd/gh-pipeline -R cli/cli trunk, a public repository with many runs; for workflow_run runs under their upstream run, use -R facebook/react main, where (Runtime) Build and Test starts (Runtime) Commit Artifacts for Meta WWW and fbsource V2 and (Runtime) Sizebot Comment.
- Apply when: A task's verification runs gh pipeline against this clone, or needs a public repository with workflow_run runs

## Name a pipeline value for its rule, not for the mark that shows it
- Type: convention
- Recorded: 2026-11-25
- Observed: task 3,5 — show-which-run-started-which-runs-under-their-upstream-run
- Learning: The planned design named the rule of step 2 of the upstream run 'derived' (pipeline.Derived), the same word as the mark that every linked run shows, also a run with the rule earlier attempt; the audit had it renamed to pipeline.EndedLast. In gh-pipeline the text package decides the marks, so a value of internal/pipeline takes the name of the rule that sets it, and a mark word that several values share names none of them.
- Apply when: Planning or naming a type or constant in internal/pipeline whose values the CLI shows as a mark or a label

## After gopls rename of a domain word, search the old word in test names and docs
- Type: pattern
- Recorded: 2026-11-25
- Observed: task 5 — show-which-run-started-which-runs-under-their-upstream-run
- Learning: gopls rename changes the identifiers only. After pipeline.Derived became pipeline.EndedLast, a t.Run name still said 'with the rule derived', and the fix after the audit acceptance sent the run back to the suite and a second clerk audit accept. Run rg for the old word over the t.Run names and docs before clerk audit accept.
- Apply when: Renaming a Go identifier whose word also appears in the t.Run names or docs of gh-pipeline, above all as an audit fix
