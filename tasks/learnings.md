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
- Observed: task 4 — list-every-run-and-job-of-a-commit-in-the-terminal-runs-of-the-commit
- Learning: Checked on the API in 2026-11: a list of workflow runs filtered by branch or created gives empty pages after 1,000 runs, and its total_count is not the real count; a compare without a page size lists the newest 250 commits, and with per_page its page 1 holds the oldest; the check suite of a push run gives before, the tip of the branch before the push; a run has the status waiting when a later job waits for an approval, so its status alone does not say that it has not started.
- Apply when: Reading workflow runs, a compare or check suites through internal/github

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
- Observed: task 2 — list-every-run-and-job-of-a-commit-in-the-terminal-runs-of-the-commit
- Learning: task cli -- main in this clone fails with 'the repository hpcsc/gh-pipeline on github.com does not exist, or the token cannot read it', because the gh account of this machine has no access to the repository. A manual check of runs and jobs works with go run ./cmd/gh-pipeline -R cli/cli trunk, a public repository with many runs.
- Apply when: A task's verification runs gh pipeline against this clone
