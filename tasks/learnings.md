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
- Observed: run-a-board-for-the-repositories-of-a-team-app-from-the-setup-page
- Learning: Tasks rated low certainty only because they add go-github or go-gh, or read a list over many pages, went green in one attempt with a clean lint: go-github v93 takes options and an http.Client, go-gh gives the session client and a test seam through http_unix_socket, and go-github has a List...Iter method for each list endpoint that reads every page. The first HTTP server, html/template page and GitHub App manifest flow of internal/server also went green in one attempt. Rate such a task by the GitHub behaviour it depends on, not by the import, the paging or the first page; the work of the setup page went to the audit (timeouts, locks, the App that GitHub keeps), not to the build.
- Apply when: Assessing the certainty of a task that adds or first uses go-github or go-gh, reads a GitHub list over many pages, or adds the first page or GitHub flow of internal/server, in gh-pipeline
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
- Observed: show-which-run-started-which-runs-the-commit-did-not-start
- Learning: clerk fixup mark refuses a file that no commit in range touches, such as a new test data file: stage the new files with git add first, then mark the tracked files with --onto, and the fixup commit takes both. clerk fixup replay folds only fixup! commits: a reword made with git commit --fixup=reword:<sha> needs GIT_SEQUENCE_EDITOR=true git rebase --autosquash <base>. To add a paragraph to a task commit's message after the replay, run git rebase -i <base> with GIT_SEQUENCE_EDITOR="/opt/homebrew/bin/gsed -i 's/^pick <sha>/reword <sha>/'" and GIT_EDITOR set to a script that appends the paragraph: git runs the editor through /bin/sh, where sed is the BSD sed, which refuses -i with no suffix. In zsh, write the paths out, because an unquoted variable reaches clerk as one argument, and write >| to overwrite a file, because noclobber refuses >.
- Apply when: Folding an audit fix that adds a file, or correcting the message of a task commit after its fixes, with clerk fixup
## Fold a fix that spans tasks onto the last commit, and name it there
- Type: pattern
- Recorded: 2026-11-25
- Observed: run-a-board-for-the-repositories-of-a-team-app-from-the-setup-page
- Learning: A fix that changes lines that several tasks added, such as a renamed test helper or a changed signature, conflicts when it folds onto the first of those tasks. Fold it onto the last commit that touched the file, and add a paragraph to that commit message that names the fix; otherwise run-verifier warns that the history hides why the code changed. Before clerk fixup replay, dry-run the fold in a temporary worktree (git worktree add --detach, then GIT_SEQUENCE_EDITOR=true git rebase -i --autosquash <base>): a conflicted replay leaves the fixup! commits on the branch. A fix next to lines that a later commit changed conflicts, and so does an edit of a const block whose alignment gofmt changed in a later commit.
- Apply when: An audit fix in gh-pipeline touches lines of more than one task commit in one file, or lines next to code that a later commit of the branch moved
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

## The story list of other runs leaves out issues runs
- Type: constraint
- Recorded: 2026-11-25
- Observed: task 3 — show-which-run-started-which-runs-the-commit-did-not-start
- Learning: Checked live in 2026-11 on cli/cli: runs of the event issues have head_branch trunk and the SHA of the newest commit of the default branch, as issue_comment runs do. The list of other runs in the story and in docs/design.md (issue_comment, pull_request_review, pull_request_review_comment, schedule, dynamic) leaves issues out, so gh pipeline shows such runs at the top level with no mark. The list is the story's, not the full set that GitHub runs on the default branch; pull_request_review was not checked live.
- Apply when: Planning or changing which runs go to Other runs on this SHA, on the CLI or the board, or reading the event list in docs/design.md as complete

## A new field of a run from the API goes in the full-struct runs test
- Type: pattern
- Recorded: 2026-11-25
- Observed: task 2 — show-which-run-started-which-runs-the-commit-did-not-start
- Learning: The TestClient/runs test 'gives every run whose head sha is the commit…' compares the whole []pipeline.Run with runs_page_1.json and runs_page_2.json. A new field of Client.run needs a value in those fixtures and in that test, with its rule in the test name. A second test of the field over the same fixture is a data point, and the audit flags it as a redundant test. Give the two sources of a field different values in the fixture, as actor and triggering_actor have.
- Apply when: Adding a field that github.Client maps from a workflow run of the REST API

## Scenarios of pipeline.New stay under t.Run("new")
- Type: convention
- Recorded: 2026-11-25
- Observed: task 3 — show-which-run-started-which-runs-the-commit-did-not-start
- Learning: TestPipeline groups by operation, and its only operation is New. A new behaviour of New, such as the upstream run or the other runs, is a group nested under t.Run("new"), not a sibling of it; the audit flagged a sibling group as a second operation. text_test.go and root_test.go each test one operation, so their top-level groups can be behaviours.
- Apply when: Adding scenarios of pipeline.New to internal/pipeline/pipeline_test.go

## clerk mutants can leave a file that a mutant wrote in the package folder
- Type: constraint
- Recorded: 2026-11-25
- Observed: task 3 — run-a-board-for-the-repositories-of-a-team-app-from-the-setup-page
- Learning: clerk mutants runs the tests in the real package folder, so a mutant that empties a path, such as dataFolder of the setup, makes a test write app.json into internal/server. After each clerk mutants run, read git status and delete such a file before clerk finish or a commit.
- Apply when: Running clerk mutants on code of internal/server that writes files under a configured folder

## An empty GH_PIPELINE variable replaces the default of its flag
- Type: constraint
- Recorded: 2026-11-25
- Observed: task 1 — run-a-board-for-the-repositories-of-a-team-app-from-the-setup-page
- Learning: urfave/cli v3 applies an environment variable that is set but empty, so GH_PIPELINE_LISTEN= gave serve the listen address "" and a random port on all interfaces in place of :8080. serve refuses an empty value, and a test that must see the default unsets the variable with t.Setenv then os.Unsetenv, never t.Setenv(name, "").
- Apply when: Adding a flag with a default and a GH_PIPELINE_* source to a command of internal/cli, or a test helper that clears those variables

## A handler of internal/server that calls GitHub has a timeout below shutdownGrace
- Type: convention
- Recorded: 2026-11-25
- Observed: task 3 — run-a-board-for-the-repositories-of-a-team-app-from-the-setup-page
- Learning: The audit of the setup found four defects of one kind: a call to GitHub whose client timeout was longer than the 20 s grace of a stop, an http.Server with no read, write or idle timeout, a lock held while the server read a request body, and a failed return that did not say GitHub keeps the App it created. A handler that calls GitHub uses context.WithoutCancel with gitHubCallTimeout, reads its form with http.MaxBytesReader before it takes a lock, and tells the person what GitHub keeps after a failure.
- Apply when: Adding a handler to internal/server that calls GitHub or reads a form, such as the sign-in return or the webhook receiver

## A fake GitHub of internal/server returns the error of a cancelled request context
- Type: recurring-finding
- Recorded: 2026-11-25
- Observed: task 3 — run-a-board-for-the-repositories-of-a-team-app-from-the-setup-page
- Learning: A fake RoundTripper that ignores r.Context() lets a test of context.WithoutCancel or of a call timeout pass with the bug in place, and the audit raised it as a test that cannot fail. The fakeGitHub of setup_test.go returns r.Context().Err() before it answers, and waits on the context when it blocks.
- Apply when: Writing a fake GitHub transport for a test of internal/server, or a test of a context, a timeout or a stop

## Test main of cmd/gh-pipeline in a child process through TestMain
- Type: pattern
- Recorded: 2026-11-25
- Observed: run-a-board-for-the-repositories-of-a-team-app-from-the-setup-page
- Learning: cmd/gh-pipeline/main_test.go runs main() when GH_PIPELINE_TEST_RUN_MAIN=1 is set, so a test starts os.Args[0] with the args of the command and sends it signals. clerk mutants cannot see the coverage of the child, so it lists the lines of main as NOT COVERED; accept them with the name of the test that fails, after a check by hand.
- Apply when: Changing cmd/gh-pipeline/main.go, its signal handling or its exit status
