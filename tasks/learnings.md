# Implementation learnings

## Test a command of internal/cli through the gh socket
- Type: pattern
- Recorded: 2026-11-25
- Observed: task 5 — list-every-run-and-job-of-a-commit-in-the-terminal-runs-of-the-commit
- Learning: go-gh reads its config one time for each process, so TestMain in internal/cli/root_test.go points GH_CONFIG_DIR at a config whose http_unix_socket is one fixed path, and each test starts its own fake GitHub on that socket with newFakeGitHub; useSession clears the gh variables and sets GH_PATH to a missing file. The fake matches an answer registered as path?name=value when the request has those values, else the path alone, so two reads of one path with different queries need the query; answerRuns serves testdata/runs.json and testdata/jobs/<run id>.json; readBody uses the absolute testdata path from TestMain, because tests change the directory.
- Apply when: Writing or changing a test of a gh pipeline command in internal/cli
## clerk mutants judges a mutant only with the tests of its package
- Type: constraint
- Recorded: 2026-11-28
- Observed: run-the-board-on-my-own-machine-with-my-gh-login-reads-within-half-the-rate-limit
- Learning: A test through cli.Run does not kill a mutant in internal/github: clerk mutants runs only the tests of the package of the mutant, and reports the missing test of the caller apart as a caller gap. Each branch of github.Client needs a test in internal/github/client_test.go, and each message that the CLI prints needs a case in the refusal table of internal/cli/root_test.go. The same holds between internal/poll and internal/server: the tests of internal/poll start the board through server.New, but they do not kill a mutant of internal/server, so a method of internal/server that only the poller reads (SessionHost of the clients, the local pace) needs its own test in internal/server.
- Apply when: Adding a read or an error branch to github.Client, a new error that the CLI prints, or a method of internal/server that only internal/poll calls, such as a method of poll.Clients
## Plan a read of github.Client and its errors as one task
- Type: pattern
- Recorded: 2026-11-28
- Observed: task 1 — run-the-board-on-my-own-machine-with-my-gh-login-repositories-named-at-the-start
- Learning: Every read and every error mapping of github.Client lands in internal/github/client.go and client_test.go, and the CLI tests of every command land in internal/cli/root_test.go. A breakdown that puts a read and its errors in two tasks makes both touch the same files, so an audit fix there can fold only into the last task that touched them (clerk fixup mark came back ambiguous twice). Give each refusal that a caller branches on its sentinel in that task: Client.Repository gave a 401 and a 403 as text, so the CLI task of the named repositories had to add ErrTokenRefused and ErrForbidden to client.go, and its affected files did not list internal/github.
- Apply when: Decomposing a story that adds a read to github.Client or a command to internal/cli, above all a message that gives different advice for each refusal of GitHub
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
## The gh session on this machine cannot read hpcsc/gh-pipeline
- Type: constraint
- Recorded: 2026-11-29
- Observed: task 4 — watch-a-commit-until-its-pipeline-ends-refreshes-of-the-pipeline
- Learning: task cli -- main in this clone fails with 'the repository hpcsc/gh-pipeline on github.com does not exist, or the token cannot read it', because the gh account of this machine has no access to the repository. A manual check of runs and jobs works with go run ./cmd/gh-pipeline -R cli/cli <ref>, a public repository with many runs; for workflow_run runs under their upstream run, use -R facebook/react main, where (Runtime) Build and Test starts (Runtime) Commit Artifacts for Meta WWW and fbsource V2 and (Runtime) Sizebot Comment. The newest commit of cli/cli trunk carries about 300 runs of issues and issue_comment events, and one read of it takes about two minutes, so a check of --watch on trunk sees no refresh end in 90 seconds; use an older commit, such as the parent of trunk, with about 25 runs.
- Apply when: A task's verification runs gh pipeline against this clone, or needs a public repository with workflow_run runs, or a manual check of gh pipeline --watch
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
- Recorded: 2026-11-27
- Observed: task 1 — run-a-board-with-no-public-address-app-with-its-webhook-off
- Learning: urfave/cli v3.14 applies an environment variable that is set but empty to a string flag and to a bool flag: GH_PIPELINE_LISTEN= gave serve the listen address "" and a random port on all interfaces in place of :8080, and an empty GH_PIPELINE_POLL reads as false. It skips an empty variable for an int flag, so an empty GH_PIPELINE_KEEP_RUNS_DAYS keeps 90. serve refuses an empty listen address, and a test that must see the default unsets the variable with t.Setenv then os.Unsetenv, never t.Setenv(name, "").
- Apply when: Adding a flag with a default and a GH_PIPELINE_* source to a command of internal/cli, above all a bool flag whose default is true, or a test helper that clears those variables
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

## Run clerk and the test suite through mise exec
- Type: constraint
- Recorded: 2026-11-25
- Observed: run-a-board-for-the-repositories-of-a-team-repositories-the-viewer-can-read
- Learning: On this machine the shell exports GOROOT for Go 1.27.1, while mise gives go 1.27.4 on the PATH, so a Go build that does not go through mise fails with 'compile: version go1.27.1 does not match go tool version go1.27.4'. clerk lets the shell variables win over mutants_env. Run 'mise exec -- clerk mutants', 'mise exec -- clerk audit run' and 'mise exec -- task test:unit'; the suite step of the run repositories-the-viewer-can-read failed with 0 tests until it ran through mise exec.
- Apply when: Running clerk mutants, clerk audit run, task test:unit, or any Go command in gh-pipeline, above all at the suite step of a run

## A new GitHub dependency is not low certainty by itself
- Type: recurring-finding
- Recorded: 2026-11-25
- Observed: run-a-board-for-the-repositories-of-a-team-repositories-the-viewer-can-read
- Learning: Tasks rated low certainty only because they add go-github or go-gh, or read a list over many pages, went green in one attempt with a clean lint: go-github v93 takes options and an http.Client, go-gh gives the session client and a test seam through http_unix_socket, and go-github has a List...Iter method for each list endpoint that reads every page. The first HTTP server, html/template page and GitHub App manifest flow of internal/server went green in one attempt, and so did the OAuth web flow of the App (the code exchange with net/http, the user token with gogithub.WithAuthToken, and the lists /user/installations). Rate such a task by the GitHub behaviour it depends on, not by the import, the paging or the first page; the work of both deliverables went to the audit (timeouts, locks, cookies, the browser), not to the build.
- Apply when: Assessing the certainty of a task that adds or first uses go-github or go-gh, reads a GitHub list over many pages, or adds a page, a sign-in or a GitHub flow of internal/server, in gh-pipeline

## clerk fixup refuses new files and does not fold amend commits
- Type: constraint
- Recorded: 2026-11-29
- Observed: watch-a-commit-until-its-pipeline-ends-refreshes-of-the-pipeline
- Learning: clerk fixup mark refuses a file that no commit in range touches, such as a new test data file or a test of another package that the branch broke: stage the new files with git add first, then mark the tracked files with --onto, and the fixup commit takes both. The fixup commit takes the whole index, so unstage each staged change of another target first: a git mv staged for the commit of one task went into the fixup of the next task that was marked. When no file of the fix is touched in range, --onto refuses too; make the commit with git commit --fixup=<sha> and run clerk fixup replay, which folds every fixup! commit. clerk fixup replay folds only fixup! commits: a reword made with git commit --fixup=reword:<sha> needs GIT_SEQUENCE_EDITOR=true git rebase --autosquash <base>. To add a paragraph to a task commit's message after the replay, run git rebase -i <base> with GIT_SEQUENCE_EDITOR="/opt/homebrew/bin/gsed -i 's/^pick <sha>/reword <sha>/'" and GIT_EDITOR set to a script that appends the paragraph: git runs the editor through /bin/sh, where sed is the BSD sed, which refuses -i with no suffix. In zsh, write the paths out, because an unquoted variable reaches clerk as one argument, and write >| to overwrite a file, because noclobber refuses >.
- Apply when: Folding an audit fix or a suite fix that adds a file, renames a file or changes a file no commit of the branch touches, or correcting the message of a task commit after its fixes, with clerk fixup
## A change to / or /signin of internal/server breaks the serve tests of internal/cli
- Type: constraint
- Recorded: 2026-11-25
- Observed: run-a-board-for-the-repositories-of-a-team-repositories-the-viewer-can-read
- Learning: serveUntilAnswered in internal/cli/root_test.go waits until GET /signin of the started board sends the browser to https://board.example.com/setup. clerk mutants runs only the tests of the package of a mutant, so no task of internal/server saw that these tests broke when / began to go to /signin; only the full suite at the suite step did, and the fix had to fold into the first task commit. Run the tests of internal/cli in the task that changes what a path of the board answers before the setup.
- Apply when: Changing the route, the redirect or the sign-in rule of a path of internal/server, above all / and /signin

## The audit of a browser flow of internal/server finds what tests of one request miss
- Type: recurring-finding
- Recorded: 2026-11-25
- Observed: run-a-board-for-the-repositories-of-a-team-repositories-the-viewer-can-read
- Learning: The build of the sign-in went green with tests that send one request at a time, and three audit rounds then found defects that only a browser shows: one fixed state cookie made two sign-ins in one browser fail (fix: a cookie named with its state), a page with private data had no Cache-Control: no-store (the Back button after sign-out), a new sign-in left the earlier sign-in of the same browser valid, and the test of the overlap passed with the bug because it chose by hand which cookies to send. Plan these as criteria of the flow, and test a flow over several requests with a net/http/cookiejar jar, as the browser type of sign_in_test.go does.
- Apply when: Decomposing or building a flow of internal/server that sets a cookie or shows private data, such as a sign-in, a setup step or a page of a repository

## In internal/server, board names the whole server, and a type for one screen is a view
- Type: convention
- Recorded: 2026-11-25
- Observed: run-a-board-for-the-repositories-of-a-team-repositories-the-viewer-can-read
- Learning: The log lines, the page text and the test helpers of internal/server call the whole server the board (boardAfterSetupWith returns *server.Server). A type named board for the page / took that word, and the design check renamed it repositoriesView, after the word view that docs/design.md uses for one screen of the board (Commits, Environments, Setup).
- Apply when: Naming a type, a file or a test of internal/server that serves one page of the board, such as the page of a repository or the environments view

## Fold each hunk of a fix that spans tasks onto the commit that added its lines
- Type: pattern
- Recorded: 2026-11-30
- Observed: task 3 — us-020-job-group-lines
- Learning: A fix that changes lines of several task commits belongs, hunk by hunk, to the commit that added each line. A rename folds onto the first commit for its definition and the call sites that commit added; a call site that only a later commit added goes in the fixup of that later commit, or the replay conflicts and aborts, as it did twice in pull-requests-from-webhooks. Build the version for the earlier commit from git show HEAD:<file> with only its edits, mark it --onto that commit, then put the final file back and mark --onto the later commit. Dry-run a fold you doubt in a temporary worktree (git worktree add --detach, then GIT_SEQUENCE_EDITOR=true git rebase -i --autosquash <base>), and run go vet -tags=unit on each commit after the replay: a test folded onto task 3 once used a name that only task 4 added. When two task commits change adjacent lines of one function, as tasks 2 and 3 of job-group-lines did in jobLines, even hunk-by-hunk fixups conflict: save the final files, write each fix of the earlier commit as a perl script, run git rebase -i with GIT_SEQUENCE_EDITOR set to a perl command that turns those picks into edit, apply the script and test at each stop, give the last commit that touches the file the final file at its conflict, and compare git range-diff or git diff <old tip> HEAD after it; this folded two audit rounds with no abort.
- Apply when: An audit fix in gh-pipeline touches lines of more than one task commit in one file, or renames a name that a later task commit also uses
## Make the store fail in a test with a SQLite trigger or a renamed table
- Type: pattern
- Recorded: 2026-11-25
- Observed: task 3 — run-a-board-for-the-repositories-of-a-team-repositories-from-signed-webhooks
- Learning: A test of internal/store or internal/server makes the store refuse a write with a trigger on a second connection to board.db, for example CREATE TRIGGER refuse BEFORE INSERT ON installations BEGIN SELECT RAISE(ABORT, 'refused'); END, and makes the read of DeliveryToWork fail with ALTER TABLE deliveries RENAME TO deliveries_aside. The run first accepted the error branches of markWorked and of the worker as rows that no test can cause, and the audit proved that reason false.
- Apply when: Closing a clerk mutants row on an error branch of internal/store, or of the worker or the receiver that call it

## A delivery posted to a board before Run leaves a signal for the worker
- Type: constraint
- Recorded: 2026-11-25
- Observed: task 4 — run-a-board-for-the-repositories-of-a-team-repositories-from-signed-webhooks
- Learning: postDelivery to a server.Server before Run keeps the delivery and leaves a signal in the buffered channel of the worker, so at start the worker works the store and then once more at once. A test that times the first wait after a store error keeps the delivery with store.KeepDelivery, which sends no signal. A test that the worker works the deliveries at start with no new request posts nothing to the restarted board.
- Apply when: Writing a test of internal/server that times the retries of the worker, or that checks what the worker does at start or after a restart

## A test that reads the log of a running board uses runningLog
- Type: convention
- Recorded: 2026-11-25
- Observed: task 4 — run-a-board-for-the-repositories-of-a-team-repositories-from-signed-webhooks
- Learning: Server.Run and the worker write log lines from their own goroutines, so a bytes.Buffer that a test reads while the board runs is a data race under -race. internal/server/worker_test.go declares runningLog, a buffer with a lock, for the log of a board that Run serves.
- Apply when: Writing a test of internal/server that calls Run or runningBoard and reads the log

## Name the error path of a background worker as criteria
- Type: recurring-finding
- Recorded: 2026-11-25
- Observed: task 3 — run-a-board-for-the-repositories-of-a-team-repositories-from-signed-webhooks
- Learning: The breakdown named no criterion for a store error in the worker of internal/server, and the audit found a runtime defect there in two rounds: no retry after an error, then a wait that did not go back to 1 second after the worker worked a delivery. Give a task that adds a worker criteria for the retry after an error, the length of each wait and its reset, and the work at start with no new request.
- Apply when: Decomposing a story of gh-pipeline that adds a goroutine that works a queue, such as the worker of internal/server or a backfill

## The ping at the creation of the App comes before the server has the webhook secret
- Type: constraint
- Recorded: 2026-11-25
- Observed: task 2 — run-a-board-for-the-repositories-of-a-team-repositories-from-signed-webhooks
- Learning: GitHub creates the App, and the ping of its webhook, before it sends the browser back to /setup/done, and the server gets the webhook secret only from that return. So the creation ping gets 401, and only a ping after the setup can get 202. A breakdown criterion said that the creation ping gets 202, and the audit found that no test could meet it. This comes from the manifest flow; nobody watched a real creation.
- Apply when: Planning or testing what POST /webhooks answers during or after the setup of the GitHub App

## A store over modernc.org/sqlite is not low certainty by itself
- Type: recurring-finding
- Recorded: 2026-11-26
- Observed: task 3 — see-the-pipeline-of-a-commit-as-a-graph-pushes-to-the-default-branch
- Learning: The breakdown called the first store task low certainty because the repository had no database. modernc.org/sqlite built for the six release targets with CGO_ENABLED=0 and passed -race at the first try, and the task needed no second attempt. The work that took several attempts and audit rounds was the worker and its retries. The first version step of the store (PRAGMA user_version, a rebuild of the tables of the backfill at open) was called low certainty too, and it went green at the first try: SQLite rolls back DROP TABLE, CREATE TABLE and PRAGMA user_version in one BEGIN IMMEDIATE transaction, and three audit rounds found only a name in it.
- Apply when: Assessing the certainty of a task of gh-pipeline that adds a table, a query, a method or a version of the tables of store.Store over modernc.org/sqlite
## A test of internal/server runs the board in testing/synctest, on an in-memory listener
- Type: pattern
- Recorded: 2026-11-28
- Observed: see-which-commit-is-live-in-each-environment-environments-page
- Learning: Each leaf test of TestWorker, TestBackfiller, TestRedeliverer, TestDeleter, TestUpdates and the tests of internal/poll runs in synctest.Test, so time.Sleep, time.After and the waits of schedule.Loop move with no real wait, and a test can check work 'every hour' or a second pass of the poll. The tests serve the board with Server.Serve(ctx, listener) on a listener of in-memory net.Pipe connections, because a goroutine that waits on a real TCP accept is not durably blocked and stops the fake clock. A goroutine that waits on a sync.Mutex is not durably blocked either: the lock of the backfiller is a channel for this reason, and a sync.Mutex held across a store write or a call to GitHub can freeze the bubble. After a time.Sleep in a test, call synctest.Wait before the assertion. A store write that waits for the write lock of SQLite sleeps in the busy handler of modernc.org/sqlite. On darwin, modernc.org/libc sleeps with time.Sleep on the fake clock, so synctest.Wait can return before the write. On Linux, it sleeps with the nanosleep system call in real time, and the fake clock stops. So a test reads a write of a background job with assert.Eventually, as requireRuns does, and not once (the poll-mode test of the installations failed 4 times in 200 under -race until it waited; fixed in 44d71af). A test that holds the write lock from a second connection must hold it in real time, as holdWriteLock does with 300 ms, and not in synctest.Test: in synctest, the release of the lock never comes on Linux, and the write fails with SQLITE_BUSY after the busy_timeout of 5 seconds, while the test passes on macOS. Three tests still use real time (100 ms each), because the setup holds a sync.Mutex across its call to GitHub. Shared fixtures are dated from fakeClockStart (2000-01-01 00:00 UTC, where synctest starts).
- Apply when: Writing or changing a test of internal/server or internal/poll that waits for a schedule, a timeout or a second pass, that reads what a background job of the board wrote to the store, or code of the board that holds a lock or waits on a timer; or a test of any package that holds the write lock of SQLite
## A store transaction that reads before it writes ignores busy_timeout
- Type: recurring-finding
- Recorded: 2026-11-26
- Observed: see-the-board-change-while-runs-work-runs-from-webhooks
- Learning: In SQLite a deferred transaction that runs a SELECT before its first write gets SQLITE_BUSY at once when another connection holds the write lock, because the busy handler does not run for the upgrade from a read. The audit reproduced it on store.MarkBackfilled. A transaction of internal/store either writes first, then reads to check, or runs inside store.writeLocked, which takes the write lock first with BEGIN IMMEDIATE (the busy timeout applies) and rolls back after a failed write or a failed COMMIT; KeepRun, KeepJob, KeepCommit and KeepOpenPullRequest use it.
- Apply when: Adding a transaction to store.Store that checks rows and then writes, or any count-then-insert in internal/store
## A number of days from a flag needs an upper bound before it becomes a time.Duration
- Type: recurring-finding
- Recorded: 2026-11-25
- Observed: task 5 — run-a-board-for-the-repositories-of-a-team-runs-of-the-last-50-commits
- Learning: time.Duration(days) * 24 * time.Hour overflows int64 above 106,751 days and wraps to a positive duration, so --keep-runs-days 1000000 made the server delete every run. The owner of the rule (server.New, with server.ErrKeepRunsDays) refuses a number outside 1 to 36500, and the CLI only adds the names of the flag and the variable to that error.
- Apply when: Adding a flag, a variable or a config field of gh-pipeline that a person sets in days, hours or minutes and that the code turns into a time.Duration

## Wrap ghinstallation and send the installation token only to api.github.com
- Type: pattern
- Recorded: 2026-11-28
- Observed: task 1 — run-the-board-on-my-own-machine-with-my-gh-login-token-that-gh-holds-now
- Learning: ghinstallation.Transport adds its token to every request it carries, also to a request that GitHub redirects to another host or to http, and it leaves open the body of an answer that refuses a token. internal/github takes the token with Transport.Token in installationTokenTransport and closes the body of an ghinstallation.HTTPError. Every transport that adds a token, the token of the gh session (github.Session) too, sits under newAPIOnlyTransport(host, base, toAPI), which adds it only to an https request for apiURLOf(host).Host: the one rule of the API address that NewClient also uses (https://api.github.com/ for github.com, https://<host>/api/v3/ for a GitHub Enterprise Server). A design check found a second copy of that rule in the first version of Session.
- Apply when: Reading GitHub with an installation token of the App or the token of gh, or adding another token transport to internal/github
## A background job of internal/server gets its own type and loop, not the worker
- Type: pattern
- Recorded: 2026-11-25
- Observed: task 4 — run-a-board-for-the-repositories-of-a-team-runs-of-the-last-50-commits
- Learning: The planned design gave the backfill and the hourly deletion to the worker, but the worker works deliveries one at a time and a criterion said that deliveries go on during a backfill of minutes. Each job became its own type (backfiller, deleter) run by a schedule.Loop, and the worker only signals the loop. A job that marks a repository done must also check that the rows it kept are still there, because the repository can leave and join the store again during the job and the cascade removes what it kept.
- Apply when: Decomposing or designing a story that adds background work to internal/server, such as a repair of stuck runs, a poll mode or a read for each repository

## Docker on this machine has buildx only inside the colima VM
- Type: constraint
- Recorded: 2026-11-25
- Observed: run-a-board-for-the-repositories-of-a-team-container-image
- Learning: The docker CLI on the Mac has no buildx plugin, and dockers_v2 of GoReleaser needs buildx. The colima VM (arm64, containerd store, QEMU for amd64) has docker with buildx v0.34.1 and mounts /Users/david.nguyen read-write. Run GoReleaser on the Mac with a shim first on PATH: a file named docker that runs exec colima ssh -- docker "$@" (colima ssh keeps the quoting of each argument and the working folder), and set TMPDIR to a folder under the home folder, because the VM cannot read /private/tmp. Run docker run and curl inside the VM with colima ssh. The auto mode refuses the download of a buildx binary into a scratch DOCKER_CONFIG.
- Apply when: Building or running the container image of gh-pipeline on this machine, such as task release:local, goreleaser release --snapshot or a docker run of the image

## The image gives /data to the user 65532 with a copy from a scratch stage
- Type: pattern
- Recorded: 2026-11-25
- Observed: run-a-board-for-the-repositories-of-a-team-container-image
- Learning: The image is gcr.io/distroless/static-debian13:nonroot, which has no shell, so RUN mkdir cannot make /data. A FROM scratch stage with WORKDIR /data makes an empty folder, and COPY --from=<stage> --chown=65532:65532 --chmod=0700 /data /data gives it to the user with mode 0700. WORKDIR /data in the final stage gives mode 0755, and COPY --from without --chmod also gives 0755. Docker copies the owner and mode of /data into a new named volume, so the server can write to it; a host folder needs install -d -o 65532 -g 65532 -m 0700. The final stage has no RUN, so a build for the other platform needs no QEMU, and the release job has no QEMU step. Check the result with docker buildx build --output type=tar and tar -tv.
- Apply when: Changing the Dockerfile of gh-pipeline, its base image, its user or its data folder


## clerk audit accept --early needs one recorded audit round
- Type: constraint
- Recorded: 2026-11-25
- Observed: run-a-board-for-the-repositories-of-a-team-container-image
- Learning: The audit step says to accept a diff with no code without a round, but clerk audit accept --early refused with no audit round recorded. One round of clerk audit run --rounds 1 over a Dockerfile, .goreleaser.yaml, ci.yml and Markdown ran all its lenses, because the scope pass does not stop on a Dockerfile: 5.8 min, 3.78 USD, one low finding about the task record. Plan that round from the start, and do the checks by hand as well, because the lenses cannot run docker or goreleaser and report each runtime claim as a coverage gap.
- Apply when: The audit step of an implement run in gh-pipeline whose diff has no Go code, such as a Dockerfile, the release config, CI or docs

## The runs of a commit include the push runs of its other branches
- Type: constraint
- Recorded: 2026-11-26
- Observed: task 4 — see-the-pipeline-of-a-commit-as-a-graph-pushes-to-the-default-branch
- Learning: Client.Runs and the store keep every run whose head_sha is the commit, on any branch, so a push run on a SHA does not show that the SHA came to the default branch: a side-branch commit of a repository whose workflows run on push to every branch has one. The planned rule of a push treated any run other than pull_request as the newest commit of a push, and the audit found it split merged side branches (high, runtime); the fixed rule takes the newest commits only from the first-parent chain of the default branch.
- Apply when: Planning a rule of gh-pipeline that decides from the runs of a commit whether it came to the default branch, such as the newest commit of a push, a deployment or the commits of a release

## Plan the template data types of a page of internal/server in its design
- Type: pattern
- Recorded: 2026-11-26
- Observed: task 4,5 — see-the-pipeline-of-a-commit-as-a-graph-graph-of-a-selected-commit
- Learning: html/template reads only exported fields, and clerk finish refuses each exported field that design.yaml does not list as an unused export, but only at the last task. Name the template data types of each page with their exported fields in the planned design; when a task adds a field the plan did not list (graph-of-a-selected-commit added ShownTitle and ShownSubject in task 4), record clerk design note in that task, because at the last task (often the docs task) the note and its design check name the wrong commit.
- Apply when: Decomposing a story of gh-pipeline that adds or changes a page of internal/server, writing its design.yaml, or adding an exported field to a template data type during the build
## A clerk mutants --id run leaves an incomplete run that clerk audit accept refuses
- Type: constraint
- Recorded: 2026-11-26
- Observed: see-the-pipeline-of-a-commit-as-a-graph-pushes-to-the-default-branch
- Learning: clerk audit accept reads the last clerk mutants run, and a run with --id tests one mutant, so it counts as incomplete; a --since-last-run after it finds no changed file and leaves that row open. Make the last run before the accept a full clerk mutants --base <base> --since-last-run over the fixed files, or accept the key of the incomplete run with the full run that came before it as the reason.
- Apply when: Closing the audit step of an implement run in gh-pipeline after a fix whose mutant was checked with clerk mutants --id

## Store.Commits gives no head commit of a pull request
- Type: constraint
- Recorded: 2026-11-26
- Observed: task 4 — see-the-board-change-while-runs-work-pushes-from-webhooks
- Learning: The store keeps the head commit of an open pull request in the commits table with on_default_branch = 0, and Store.Commits gives only commits of the default branch, at most the count asked: the page asks for the 50 newest. Store.Commit(ctx, repositoryID, sha) reads one commit of a repository, a head commit included, as a store.HeldCommit whose OnDefaultBranch is the flag, and gives found = false for a SHA that the store holds only for another repository. Membership in the pushes of the page no longer tells whether a commit is on the default branch, because the pushes hold only the 50 newest commits; read HeldCommit.OnDefaultBranch (pipeline.Push.Holds is gone).
- Apply when: Planning a view of gh-pipeline that shows a selected commit, which can be the head commit of a pull request or a commit older than the 50 newest, or a rule that reads commits of internal/store other than the pushes
## The counts of a backfill log line count each kept row once, after the keep
- Type: recurring-finding
- Recorded: 2026-11-28
- Observed: task 3 — see-which-commit-is-live-in-each-environment-commits-of-live-deployments
- Learning: Two audit rounds raised the counts of the backfill log lines (commits, runs, open_pull_requests), which docs/server.md states as what the backfill kept: runs of a head commit that is also a commit of the default branch counted twice, and runs counted before a keep that the store refused. Add to a count only after the store keeps the row, and read a commit that the backfill already read (map it by SHA) only once. A keep that checks a row inside the write lock and keeps nothing when the row is gone must say so to its caller: Store.KeepDeployedCommit returns kept, and liveCommits counts the runs only when kept is true (a caller gap of clerk mutants showed the uncounted branch).
- Apply when: Adding a read or a keep to the backfill of internal/server, such as the workflow files of the runs or the commit of a live deployment, or changing what its log lines count
## clerk design note names the task open at the time
- Type: constraint
- Recorded: 2026-11-26
- Observed: see-the-board-change-while-runs-work-pushes-from-webhooks
- Learning: clerk design note records the task that is open when it runs, and clerk design prompt then names that task's commit, so a note for an audit or design-check fix folded into an earlier task points the reviewer at the wrong commit. With no task open (after the last task), the prompt names the tip of the branch, which in pushes-from-webhooks was the documentation commit. Add the commit that declares the name to the reviewer's prompt.
- Apply when: Recording a design change with clerk design note for a fix that folds into an earlier task commit, or spawning the design check of such a note
## internal/cli/text owns the marks that gh pipeline and the board share
- Type: convention
- Recorded: 2026-11-26
- Observed: task 1,3,4 — see-the-pipeline-of-a-commit-as-a-graph-graph-of-a-selected-commit
- Learning: The state of a run or a job is pipeline.State (Run.State, Job.State), and internal/cli/text exports what both screens show of it: Icon(state), Duration(d), RunTimeOrStatus(run, now) and JobRunTimeOrStatus(job, now); internal/server imports them and keeps only its CSS class and word per state. Two design checks and an audit round raised each copy of a mark in internal/server (a run time format, an icon table, a run-time-or-status rule that already disagreed on neutral), and raised the import of a CLI package as a cost; the run kept the import, because the package is a leaf that imports only internal/pipeline.
- Apply when: Planning or building a page of the board or a CLI view of gh-pipeline that shows the state, the icon, the run time or the duration of a run, a job or a pipeline

## clerk mutants with the base of the run reads every changed file and stops at its limit
- Type: constraint
- Recorded: 2026-11-26
- Observed: see-the-pipeline-of-a-commit-as-a-graph-graph-of-a-selected-commit
- Learning: After audit fixes, clerk mutants --base <the base of the run> --since-last-run compared the kept run with HEAD, read all 11 changed files of the branch (498 mutants) and stopped at its 10-minute limit with an incomplete run; the mutants lens of an audit round stops at the same limit. Run it with --base set to the commit before the fixes (the head before clerk fixup mark), or with no --base before the fixes are marked, so it reads only the lines of the fixes.
- Apply when: Running clerk mutants after audit or design-check fixes in gh-pipeline, before clerk fixup replay or clerk audit accept

## Look at a page of internal/server with a dump test and headless Chrome
- Type: pattern
- Recorded: 2026-11-29
- Observed: task 3 — us-010-link-labels
- Learning: The board needs a GitHub App and a sign-in, and Chrome through claude-in-chrome opens neither file:// nor a server on 127.0.0.1 that the sandboxed shell starts. For a static look, a temporary unit test in internal/server writes getAs(board, path, viewer).Body to the scratchpad, then '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome' --headless=new --screenshot --window-size=W,H file://... shows it; a minimum window width near 500 crops a screenshot at 420, so use 540 or more. A state that a control with no script sets, such as the switch or a zoom, shows in a dump when the test replaces the markup of the control with its checked form. For the scripts of the board (htmx, the stream, the count, the times), a temporary unit test runs a board on freeAddress, posts deliveries from a small control httptest server, and starts node (no packages: Node 26 has fetch and WebSocket) with a script that starts headless Chrome with --remote-debugging-port, sets the sign-in cookie with Network.setCookie and the url of the page, and reads the DOM with Runtime.evaluate after each step; a TCP proxy that closes its connections checks the reconnect, and an httputil.ReverseProxy that holds the htmx fetches (header HX-Request) checks overlapping updates. To check what an update keeps, the test needs no delivery: it runs board.Serve on net.Listen tcp 127.0.0.1:0, and the script keeps the old svg in window, calls htmx.trigger('#follow', 'sse:update') with Runtime.evaluate (the CSP of the page does not stop it), waits until the svg is a new element, and reads the control again (link-labels). The stream sends one update at once, and its swap runs the htmx:oobAfterSwap listeners, so a check of what a script does at the load blocks the stream with Network.setBlockedURLs (urls ['*/updates*']): without the block, the check passes with the call at the load removed (viewer-time-zone). Emulation.setTimezoneOverride and Emulation.setLocaleOverride set the time zone and the language of the page. The go test that starts Chrome runs with the sandbox off. Remove each temporary test with /bin/rm -f.
- Apply when: Looking at a page of the board in a browser to check a layout, a graph, a narrow screen, or the behaviour of its scripts (htmx swaps, the stream of updates, what an update keeps, the count of run times, the times in the time zone of the viewer), as the build step asks for UI
## github.Client methods only read; a rule that the CLI and the board share goes on a type both call
- Type: convention
- Recorded: 2026-11-26
- Observed: task 1 — see-the-pipeline-of-a-commit-as-a-graph-runs-by-what-started-them
- Learning: Two design checks blocked Client.GiveUpstreamWorkflows, a method that read the workflow files of the workflow_run runs and then gave the runs their upstream workflows: every other Client method returns what it reads, and the backfill needed the read without the rule. The fix was Client.WorkflowFiles(ctx, sha, paths), which reads each path once, and the rule on github.WorkflowFiles.GiveUpstreamWorkflows, which the CLI (live files) and the commits view (stored files) both call; the event test is pipeline.Run.StartedByAnotherRun.
- Apply when: Adding to gh-pipeline a rule over GitHub data that both gh pipeline and the board apply, such as the needs or the YAML key of a job from its workflow file

## Before a backfill keeps data that a client read already fetches, check that read for the same calls
- Type: pattern
- Recorded: 2026-11-26
- Observed: task 1 — see-the-pipeline-of-a-commit-as-a-graph-runs-by-what-started-them
- Learning: The plan of runs-by-what-started-them had the backfill read the workflow file of every run path, while Client.Runs already read the file of each workflow_run run for gh pipeline, so the backfill would have read those files twice and its call count in docs/server.md would be wrong. The run moved the file read out of Client.Runs, which changed internal/cli/root.go outside the planned files.
- Apply when: Decomposing a story of gh-pipeline in which the backfill of internal/server reads and keeps data that a read of github.Client already fetches inside another read, such as workflow files, jobs or check suites

## SHA names a commit in gh-pipeline; the hash of a file is BlobSHA
- Type: convention
- Recorded: 2026-11-26
- Observed: task 1 — see-the-pipeline-of-a-commit-as-a-graph-runs-by-what-started-them
- Learning: A design check raised WorkflowFile.SHA: every other SHA in the code (Commit.SHA, HeadSHA, MergeCommitSHA, the sha parameter of Client.Runs) is a commit, so a reader takes a file's SHA for the commit it was read at, and a store keyed by it would keep one copy per commit. The field and the store columns are BlobSHA, blob_sha and workflow_blob_sha.
- Apply when: Naming a field, a column or a parameter of gh-pipeline that holds a hash that is not a commit, such as the SHA that the contents endpoint gives a file

## A new argument of a store keep method changes the tests of internal/server and internal/cli
- Type: pattern
- Recorded: 2026-11-26
- Observed: task 2 — see-the-pipeline-of-a-commit-as-a-graph-runs-by-what-started-them
- Learning: Task 2 added the workflow files to Store.KeepCommit and KeepOpenPullRequest, and its commit had to change backfiller.go, commits_view_test.go, deleter_test.go and cli/root_test.go, which its affected files did not list. A later fix to commits_view_test.go then came back ambiguous from clerk fixup mark, because two task commits touched it. A gofmt -r rewrite such as 'a.KeepCommit(b, c, d, e) -> a.KeepCommit(b, c, d, e, nil)' changes every caller in one step.
- Apply when: Planning or building a task of gh-pipeline that adds a parameter to a keep or a read method of store.Store that tests of other packages call

## Tests of internal/layout assert the rules of a placement, not its pixels
- Type: pattern
- Recorded: 2026-11-26
- Observed: task 2 — see-the-pipeline-of-a-commit-as-a-graph-jobs-in-the-order-of-needs
- Learning: The graph tests check relations through helpers: no two boxes or bands over each other, a column right of another, a line named by the boxes it joins (linesOf, bandOf, boxesByName in graph_test.go). clerk mutants then leaves the size constants (a gap of 40 as 39 or 41, the width and height of a start point swapped) and loop mutants that time out; the run accepted those with the rule that the tests check, rather than pinning pixel values. Three more rules killed the formula mutants of the box of a run in jobs-in-the-order-of-needs: the same margin at the left, the right and the bottom of its job boxes (requireEvenMargins), no empty column between two columns (requireSideBySide), and no room for one more row of icons below the last row.
- Apply when: Writing tests or closing clerk mutants rows for internal/layout, such as the columns of needs and the matrix boxes of jobs-in-the-order-of-needs
## Bound the work that a stored workflow file can cause on a page
- Type: recurring-finding
- Recorded: 2026-11-26
- Observed: task 1 — see-the-pipeline-of-a-commit-as-a-graph-jobs-in-the-order-of-needs
- Learning: The audit of jobs-in-the-order-of-needs found two costs that the text of a workflow file sets with no bound: a job name with 170,000 ${{ }} compiled one regexp on each render (2.5 s, 848 MB), and a need written many times drew one SVG line each (a 22.8 MB page). The fixes cap the wildcards of a name at ten (workflow.maxWildcards) and keep each need once; the board reads files that any writer of a repository controls, and the file of a workflow_run run at its head SHA is one that GitHub did not check.
- Apply when: Adding code to gh-pipeline that turns the content of a workflow file into regexps, layout boxes, lines or page markup, such as the environment of a job or the input of a reusable workflow

## A value that a parser gives and pipeline.Job holds is one type of internal/pipeline
- Type: pattern
- Recorded: 2026-11-26
- Observed: task 2 — see-the-pipeline-of-a-commit-as-a-graph-jobs-in-the-order-of-needs
- Learning: The plan of jobs-in-the-order-of-needs put workflow.Job in internal/workflow and copied its key, name and needs onto pipeline.Job as loose fields. Three design checks in a row moved it: the word Job belongs to pipeline.Job, loose fields let a job carry needs with no key, and the layout and the page each checked for an empty key. The shape that held is pipeline.YAMLJob, which workflow.YAMLJobOf returns, pipeline.Job holds as one pointer, and layout.JobBox carries for its jobs.
- Apply when: Planning a story of gh-pipeline that gives runs or jobs data parsed from a workflow file, such as the environment of a job, or writing its design.yaml

## A design-check fix that renames a planned new type needs a note for the planned name
- Type: constraint
- Recorded: 2026-11-26
- Observed: task 5 — see-the-pipeline-of-a-commit-as-a-graph-jobs-in-the-order-of-needs
- Learning: clerk finish at the last task refuses each new type of the planned design that the code does not declare (design-absent-type). In jobs-in-the-order-of-needs the docs task was refused for workflow.Job, which design-check fixes had renamed tasks earlier, and its note started one more design check. Record clerk design note with the planned name in the same step as the fix that renames, moves or removes the type.
- Apply when: Fixing a design-check finding of an implement run in gh-pipeline by renaming, moving or removing a type that the planned design names as new

## Test a no-script control of a page through its ids, its wrapper and its rule
- Type: pattern
- Recorded: 2026-11-26
- Observed: task 4 — see-the-pipeline-of-a-commit-as-a-graph-jobs-in-the-order-of-needs
- Learning: The zoom of the commits page is radio buttons with labels and one .zoomable:has(#zoom-N:checked) rule for each control. Two audit rounds found that its tests could not fail: a test of the label texts and a test of the CSS text still passed with the ids of two labels swapped, with the .zoomable wrapper removed, and with the max-height of the frame removed. The tests that held read each control as its id, label and checked state, take the share from the label to find the rule of that id, and match the wrapper that the selector names around the controls and the svg.
- Apply when: Writing tests for a control of internal/server that works with CSS and no script, such as a radio group, a details element or a :has() rule

## A test of first-in-file order gives the job that must win a key that sorts last
- Type: pattern
- Recorded: 2026-11-26
- Observed: task 1 — see-the-pipeline-of-a-commit-as-a-graph-jobs-in-the-order-of-needs
- Learning: actionlint gives the jobs of a workflow as a map by lower-case key, and workflow.Parse sorts them by their position in the file. The audit found that a sort by key lived, because the first matching job in the test also came first by key. Give the item that must win a key that sorts after the other items that also match.
- Apply when: Testing code of gh-pipeline that orders the items of a Go map by their position in a file, such as the jobs of internal/workflow

## Every writer of a run keeps it at the newer state, the backfill too
- Type: recurring-finding
- Recorded: 2026-11-26
- Observed: task 2 — see-the-board-change-while-runs-work-runs-from-webhooks
- Learning: Once webhooks write runs and jobs, the backfill's old delete-and-insert of a run put back an older state that it read from GitHub before the webhook came, and dropped jobs that KeepJob had added; the audit reproduced it (high). store.keepRun is now the one keep of a run for KeepCommit, KeepOpenPullRequest and KeepRun: attempt first, then the rank, each job by its own rank, and the link to the workflow file in its own statement outside the rank gate.
- Apply when: Adding another writer of rows that the backfill of internal/server also writes, such as a push or pull_request delivery that keeps commits, or the poll mode, or changing store.KeepCommit or KeepOpenPullRequest

## A mark that a running pass of a schedule.Loop writes over must live in the job
- Type: pattern
- Recorded: 2026-11-26
- Observed: task 4 — see-the-board-change-while-runs-work-runs-from-webhooks
- Learning: Store.MarkToBackfill deletes the backfills row, and a backfill of the same repository that was already running wrote the row again at its end, so the mark was lost (audit, medium runtime). The backfiller records a mark under a lock, forgets it when its backfill of that repository starts, skips MarkBackfilled when a mark came since, and signals its own loop in the same call.
- Apply when: Adding a mark, a flag or a request for another pass that a running job of internal/server clears or writes at its end, such as the repair of stuck runs, a mark from the poll mode, or a redelivery

## A worker check outside the write lock must not lead to a keep that can insert
- Type: recurring-finding
- Recorded: 2026-12-03
- Observed: us-025-error-annotations
- Learning: The worker reads the store to decide whether to read GitHub, and GitHub reads cannot happen inside the write lock. When the check said the commit was not held, the worker still called Store.KeepRun, and a backfill that kept the commit in between made KeepRun insert the run with no jobs and no workflow file (audit, medium runtime, round 3). On the path where the check refuses, call no keep that can insert. The same shape came back at the start of the local mode: a separate read of the installations before ReplaceRepositories let an installation that another process kept in between lose its repositories (143 of 3000 starts in an audit test). A check that needs no GitHub goes inside the writeLocked transaction of the write it guards, as ReplaceRepositories now does with store.ErrHoldsInstallation; a test that holds the write lock with an uncommitted row (holdWriteLock) proves it. It came back a third time as a bound: the cap of 20 jobs with error annotations for each attempt was checked only in the report of the keep (RunOfKeptJob, AnnotationsToRead) before the read of GitHub, and in the poll mode the poll and the worker each have a keeper, so the two went over the cap (audit of error-annotations, medium runtime, 5 of 5 runs of a scratch test). Store.KeepAnnotations now checks the cap in its INSERT ... SELECT, so the check and the write are one statement.
- Apply when: Writing code of gh-pipeline that reads the store to decide on a write in another call, in the worker, the poll, the backfill or the start of the board, such as a push or pull_request delivery that keeps commits that the store did not hold, a guard before a replace of the store, or a bound on the rows that a keep after a read of GitHub may add
## The rank of a run delivery is not pipeline.Run.State
- Type: constraint
- Recorded: 2026-11-26
- Observed: task 2 — see-the-board-change-while-runs-work-runs-from-webhooks
- Learning: pipeline.Run.State shows a queued run with a started job as in progress, but in the order of deliveries a queued state must not replace a started one, and a waiting run counts as started only after a job of it started. Task 2 (medium) needed a second attempt because the first rank used State with the held jobs; store.runRank reads the status and asks State only for a waiting run.
- Apply when: Comparing two states of a run or a job from webhooks, the REST API or a poll, to decide which one wins, or deriving a display state from a stored status

## A server test of a recorded workflow_run payload sets created_at relative to now
- Type: pattern
- Recorded: 2026-11-26
- Observed: task 3 — see-the-board-change-while-runs-work-runs-from-webhooks
- Learning: The recorded payloads carry fixed dates, and the worker keeps no run that GitHub created before the days to keep runs (90 in the test boards), so a test with the recorded created_at passes today and fails three months later. worker_test.go runPayload and postRunWith set workflow_run.created_at to time.Now minus an hour, and the expected run takes the same time.
- Apply when: Writing a test of internal/server that posts a recorded workflow_run or workflow_job payload, or adding a cutoff by age to the worker

## The deletion loop runs at start and hides a kept old run from a server test
- Type: constraint
- Recorded: 2026-11-26
- Observed: task 3 — see-the-board-change-while-runs-work-runs-from-webhooks
- Learning: schedule.Loop runs the deleter once at start, at the same time as the worker, so a server test that posts a run older than the days to keep runs can find no run row even when the worker kept it; a mutant that removed the age check lived for that reason. Assert that the worker read nothing from GitHub (fakeGitHub.requests) as well as the rows.
- Apply when: Testing in internal/server that the worker or the backfill skips a run older than the days to keep runs, or closing a clerk mutants row on that check

## A time limit of a criterion must hold the sum of the GitHub timeouts on its path
- Type: pattern
- Recorded: 2026-11-26
- Observed: see-the-board-change-while-runs-work-runs-from-webhooks
- Learning: US-009 says a new run shows within 10 seconds, but the worker keeps a new run only after up to three GitHub requests (token, jobs, workflow file), each with a timeout of 10 seconds, so a slow GitHub breaks the limit while the tests with a fake pass. The plan gate approved the timeout without that sum. When a criterion names a time, plan the reads on its path to fit it, or keep the change first and add what the reads give after.
- Apply when: Decomposing a story of gh-pipeline whose criterion names a time to show a change, such as within 10 seconds of a webhook, when the path to the store reads GitHub, such as the commits of a push or the head commit of a pull request

## A store method that a later task adds puts store.go in two task commits
- Type: pattern
- Recorded: 2026-11-26
- Observed: task 4 — see-the-board-change-while-runs-work-runs-from-webhooks
- Learning: Task 4 added Store.MarkToBackfill to store.go, which task 2 owned, so every later audit fix of the store needed clerk fixup mark --onto, and the run recorded an ambiguous fixup. Put every new store.Store method of a story in the store task, and let the worker task only call it.
- Apply when: Decomposing a story of gh-pipeline that adds methods to store.Store for a worker or a backfill task

## The redelivery endpoint of the App webhook answers 202, and 422 also for a limit
- Type: constraint
- Recorded: 2026-11-26
- Observed: task 1,2 — see-the-board-change-while-runs-work-failed-deliveries-sent-again
- Learning: go-github gives the 202 Accepted of POST /app/hook/deliveries/{id}/attempts as *gogithub.AcceptedError, so Webhook.Redeliver counts it as success. GitHub documents 422 on that endpoint for a validation failure and for an endpoint that it limits, so only 400 and 404 name one delivery (github.ErrCannotRedeliver) and a 422 ends the pass; the audit reproduced a whole pass lost when 422 left out deliveries. Nobody checked live that a try with no answer has status_code 0.
- Apply when: Changing Webhook.Redeliver, Webhook.FailedDeliveries or the redeliverer of internal/server, or calling another GitHub endpoint through go-github that answers 202

## Plan a GitHub list that a server job reads as a narrow value with its rule in internal/github
- Type: pattern
- Recorded: 2026-11-26
- Observed: task 1,2 — see-the-board-change-while-runs-work-failed-deliveries-sent-again
- Learning: The planned design gave the redeliverer github.DeliveryAttempt with every field of a listed try, the choice of one try for each failed delivery in internal/server, and App methods that took the HTTP client on each call. Four design checks moved the rule to Webhook.FailedDeliveries, the result to FailedDelivery{ID, FailedAt, unexported tryID} that Redeliver takes back, and the calls to a Webhook that App.Webhook returns, as App.Client returns a Client.
- Apply when: Decomposing a story of gh-pipeline in which a job of internal/server reads a list of GitHub and acts on part of it, or writing its design.yaml

## GitHub keeps the tries of a webhook delivery for 3 days
- Type: constraint
- Recorded: 2026-11-26
- Observed: task 3 — see-the-board-change-while-runs-work-failed-deliveries-sent-again
- Learning: The list and the redelivery of the deliveries of an App webhook, and Recent Deliveries on GitHub, reach back 3 days, so neither the server nor a person can send an older delivery again. A criterion that kept the steps by hand for an older delivery could not hold; the docs tell the operator to remove the repositories from the installation of the App and add them again, which makes GitHub send a new installation_repositories delivery.
- Apply when: Planning a criterion or a doc of gh-pipeline about a failed webhook delivery, the redeliverer, or a stop of the board of more than 3 days

## A mutant of internal/server or internal/poll runs the whole suite of its package
- Type: constraint
- Recorded: 2026-11-26
- Observed: task 3 — see-the-board-change-while-runs-work-pushes-from-webhooks; changed on 2026-11-28 after run-a-board-with-no-public-address
- Learning: mutants tests each mutant with every test of its package. With the real clock, the internal/server suite took 100 to 170 s, and the audits of changes-from-polls and polls-within-the-rate-limit took hours (one run of 656 mutants took about 2 hours). Since 7f2cdf5 the server tests run on the fake clock of testing/synctest, and since 71229b0 the pollers are in internal/poll: with no -race, internal/server takes about 4 s and internal/poll about 1.6 s. So: (1) use clerk mutants with its 10-minute limit, and do not run the raw tool on the whole branch with no limit; (2) after the fixes of an audit round, `clerk mutants --base <the base of the run> --since-last-run` tests only the lines that changed since the last run and the lines of the rows that are still open; (3) when a run still stops at the limit, find the test that waits real seconds and fix it, because `clerk verify` reports it as a slow test; (4) a new test waits no real seconds (see "A test of internal/server runs the board in testing/synctest").
- Apply when: Running clerk mutants on a change to internal/server or internal/poll, or when a mutants run stops at its time limit
## A reader of a webhook delivery gives found = false for a delivery that the board ignores
- Type: convention
- Recorded: 2026-11-26
- Observed: task 1 — see-the-board-change-while-runs-work-pushes-from-webhooks
- Learning: The planned design gave github.PushChange the fields Branch and DefaultBranch and the method ToDefaultBranch, so that the worker could skip a push to another branch; the audit found the two fields exported only for the tests and the method reading as a command. ReadPushChange now gives found = false for a push that is not to the default branch, as ReadInstallationChange does for an action that changes nothing, and PushChange holds only what the worker keeps (Repository, Before, After).
- Apply when: Planning or writing a reader of a webhook delivery in internal/github, such as github.PullRequestChange, or its design.yaml

## A reader of internal/github reads a go-github payload only through its Get methods
- Type: convention
- Recorded: 2026-11-26
- Observed: task 1 — see-the-board-change-while-runs-work-pushes-from-webhooks
- Learning: ReadPushChange read event.GetRepo().ID and .FullName as fields, so a signed push payload with no repository panicked in the worker, which has no recover (audit, medium runtime). Read every pointer of a go-github payload through its nil-safe Get method, and build a value for newRepository with gogithub.Ptr(x.GetID()), as the other readers do.
- Apply when: Writing or reviewing a reader of a webhook delivery or of a REST answer in internal/github over a go-github type

## A test of the pushes gives a commit with no run a time relative to now
- Type: pattern
- Recorded: 2026-11-26
- Observed: task 3 — see-the-board-change-while-runs-work-pushes-from-webhooks
- Learning: pipeline.Pushes makes a commit of the first-parent chain with no run and a time before the days to keep runs a push of its own, so a test whose older commit of a push has a fixed date passes today and shows no '+N in push' 90 days later (audit round 2). Give each commit with no run in such a test a time relative to time.Now, as commits_view_test.go does.
- Apply when: Writing a test of internal/server or internal/pipeline that checks the pushes of a page or '+N in push', or a worker test that keeps commits of a push

## The state of a pull_request delivery, not its action, says whether the pull request is open
- Type: constraint
- Recorded: 2026-11-26
- Observed: task 1 — see-the-board-change-while-runs-work-pull-requests-from-webhooks
- Learning: GitHub sends edited and other actions for a merged or closed pull request too, so a reader that mapped the action edited to an open change put a merged pull request back on the board as open (audit high, reproduced). github.ReadPullRequestChange decides from pull_request.state for opened, reopened, synchronize, edited and closed, and takes the merge commit only when merged is true; an edit after the merge keeps the new title as merged.
- Apply when: Reading a GitHub webhook whose action does not fix the state of its object, such as pull_request, issues or check_run, or adding an action to github.ReadPullRequestChange

## A backfill that writes what it read skips the rows that deliveries changed after the read
- Type: pattern
- Recorded: 2026-11-26
- Observed: task 3 — see-the-board-change-while-runs-work-pull-requests-from-webhooks
- Learning: The backfill of internal/server reads the open and merged pull requests, then writes them over seconds, and DeletePullRequestsExcept deletes what it did not read; a pull_request delivery in between was put back older or deleted, and a backfilled repository is not read again. A first fix that made the backfill read the repository again after each such delivery can loop and use up the rate limit of a busy repository (design check). backfiller.writeDelivered records the number of each pull request that the worker writes while recordDeliveredPullRequests is on, under the lock that the pull request writes of the backfill take (withDeliveredPullRequests); the backfill skips those numbers in its open and merged writes and keeps them in its delete, and its cache of a read head commit carries the runs and files, because a delivery can take that commit out of the store before a later pull request with the same head.
- Apply when: Adding a worker or poll writer of rows that the backfill of internal/server also lists and writes, or deletes when it did not read them, such as pull requests, deployments, environments or check runs

## GitHub can send the closed delivery of a merge before its push, and a merged pull request never opens again
- Type: constraint
- Recorded: 2026-11-26
- Observed: task 2 — see-the-board-change-while-runs-work-pull-requests-from-webhooks
- Learning: Removing the head commit of a merged pull request at its closed delivery lost the runs of that commit when the push of a merge commit came after it, because the worker keeps the older commits of a push with no runs (audit high, reproduced). Store.KeepMergedPullRequests keeps the head commit with its runs, and only DeletePullRequestsExcept removes it. Store.KeepOpenPullRequest changes nothing for a pull request that the store holds as merged, so a late or redelivered opened, synchronize or edited delivery does not open it again; a late open after a close with no merge still reopens it, because the store keeps no record of that close.
- Apply when: Changing what a closed, merged or push delivery removes from the store of gh-pipeline, planning the order of pull_request and push deliveries, or the effect of a redelivery on the pull requests

## A cleanup that waits for the next backfill can wait for ever
- Type: constraint
- Recorded: 2026-11-26
- Observed: see-the-board-change-while-runs-work-pull-requests-from-webhooks
- Learning: The backfill reads a repository once, and again only after the worker marks it or an installation delivery adds it, so a row that only DeletePullRequestsExcept removes, such as the head commit of a squash-merged pull request, can stay for good; both the plan of pull-requests-from-webhooks and its first fix said that the next backfill removes it (audit, round 3). Plan a removal that a delivery or the hourly deleter makes, or say in the criteria and in docs/server.md that the row stays.
- Apply when: Planning a removal, a cleanup or a correction of rows in gh-pipeline that relies on the backfill, or writing 'the next backfill' in a criterion or in docs/server.md

## Plan the worker work of one delivery kind in one task
- Type: pattern
- Recorded: 2026-11-26
- Observed: see-the-board-change-while-runs-work-pull-requests-from-webhooks
- Learning: pull-requests-from-webhooks put the open path of pull_request deliveries in task 3 and the closed path in task 4, so both changed internal/server/worker.go and worker_test.go; each audit fix of those files needed clerk fixup mark --onto and a split by hunk, two replays conflicted and aborted, and one fix of the backfill landed in the task 3 commit although only the closed path of task 4 needed it (run-verifier). Keep the store work in its own task, and give the worker one task for each delivery kind, unless each path is larger than a task.
- Apply when: Decomposing a story of gh-pipeline that adds the work of a webhook delivery kind to the worker of internal/server, with more than one action or state

## A stream of internal/server moves its write deadline on each line, and its tests model the deadline
- Type: pattern
- Recorded: 2026-11-27
- Observed: task 2 — see-the-board-change-while-runs-work-updates-with-no-reload
- Learning: The http.Server of Run has a WriteTimeout of 60 seconds that ends any answer, so a server-sent stream must call http.NewResponseController(w).SetWriteDeadline before each line; its ReadTimeout of 30 seconds does not end a stream on Go 1.27, so a SetReadDeadline is not needed. A real-time test of 60 seconds is too slow, so updates_test.go tests a stream through board.ServeHTTP in synctest with a streamRecorder whose Write fails after a deadline of 60 seconds that SetWriteDeadline moves, which catches a missing deadline line.
- Apply when: Adding or changing a long-lived answer of internal/server, such as the stream of updates, a long poll or a download, or the timeouts of the http.Server in Run

## A long-lived answer of internal/server checks the access of its viewer again before each write
- Type: recurring-finding
- Recorded: 2026-11-27
- Observed: task 2 — see-the-board-change-while-runs-work-updates-with-no-reload
- Learning: Two audit rounds found the stream of updates checking only at open: a viewer who lost the repository, or whose token GitHub refused, kept getting updates. The stream now checks signIns.ended and signIns.canRead (the cached list of the viewer, read again after 10 minutes) before each line, and answers 401 with no redirect when GitHub refuses the token, because an EventSource cannot follow a sign-in page.
- Apply when: Planning or building an answer of internal/server that stays open, such as a stream of server-sent events or a long poll, or any answer that sends data of a repository after the request started

## An htmx element that swaps itself out of band needs hx-sync="this:replace"
- Type: constraint
- Recorded: 2026-11-27
- Observed: task 4 — see-the-board-change-while-runs-work-updates-with-no-reload
- Learning: The #follow element of the commits page fetches the page on each update and swaps itself with hx-select-oob. With the default sync, htmx queues a second trigger that comes during a fetch on that element, and drops it when the swap replaces the element, so the page kept an old state (a completed run stayed in progress). hx-sync="this:replace" aborts the fetch in progress and fetches the newest state; a headless Chrome check with a proxy that held each fetch for 1.5 seconds showed both. No Go test can show it, and the audit lenses could not run a browser.
- Apply when: Adding htmx to a page of the board, above all an element with hx-get that is also in its own hx-select-oob or swap target, or any page that follows the stream of updates

## A criterion that a change sends nothing when it changes nothing needs a keep of the store that says whether it changed a row
- Type: recurring-finding
- Recorded: 2026-11-27
- Observed: task 3 — see-the-board-change-while-runs-work-updates-with-no-reload
- Learning: Task 3 of updates-with-no-reload said that a delivery that changes nothing sends no update, but store.KeepRun and KeepJob do not report whether they changed a row, so an older or repeated state of a held run or job still sends an update; the branch landed with that limit (decision 14). Plan the report of the change in the store task, or write the criterion for the cases that the worker can tell (a commit, a run or a repository that the store does not hold).
- Apply when: Decomposing a story of gh-pipeline whose criteria say that the worker, the backfill or a poll sends, logs or counts nothing for a write that changes nothing

## Put a criterion under the task that first makes it testable through the public API
- Type: pattern
- Recorded: 2026-11-27
- Observed: task 2 — see-the-board-change-while-runs-work-updates-with-no-reload
- Learning: In updates-with-no-reload, task 2 owned the merge of updates and the limit of one update each second, but nothing could send an update before the worker did in task 3, so its tests and its loop landed in task 3 and the verifier flagged task 2 as split over commits. The breakdown should have put that criterion under task 3.
- Apply when: Decomposing a story of gh-pipeline into tasks where a mechanism (a stream, a queue, a loop) comes in one task and its first producer or caller in a later one

## A board with webhooks reads the tries of its webhook at start, and the fake GitHub keeps those requests apart
- Type: convention
- Recorded: 2026-12-02
- Observed: task 1 — rate-limit-check
- Learning: Each server test of a board with webhooks and a private key that parses gets a GET of /app/hook/deliveries from the redeliverer at start; a board with Config.Poll starts no redeliverer and asks for no try. fakeGitHub.requests() and timesLeftOfRequests() leave out every request under /app/hook/, which webhookRequests() and timesLeftOfWebhookRequests() give, and neither the release hold of the fake nor contextIgnoringGitHub holds them. requests() also leaves out each GET /rate_limit, which rateLimitReads() gives with its time and its authorization, because every board reads the rate limit after each minute with no other read; the release hold still holds those reads. The request of that job for an installation token stays in requests().
- Apply when: Writing a test of internal/server that reads fakeGitHub.requests(), webhookRequests() or rateLimitReads(), holds requests of the fake, adds a job that calls GitHub at start or after a wait, or starts a board in the poll mode
## The webhook secret is not one of the credentials of the GitHub App
- Type: convention
- Recorded: 2026-11-27
- Observed: task 2 — run-a-board-with-no-public-address-app-with-its-webhook-off
- Learning: In gh-pipeline the credentials of the App are its ID, slug, client ID, client secret and private key, which github.App.HasAllCredentials checks; the webhook secret is apart, because GitHub keeps it with the webhook settings and a board in the poll mode needs none. So HasAllCredentials does not say that a board can check a delivery: setup.canUse holds that rule (a board with webhooks needs the webhook secret), and a test name or a message must not call the webhook secret a credential.
- Apply when: Writing a check, a message or a test name about the credentials of the App or its webhook secret in internal/github or internal/server, such as a move between the poll mode and webhooks, the receiver, the redeliverer or the local mode

## A test of a sort over the values of a Go map lists three items in an order that no rotation sorts
- Type: pattern
- Recorded: 2026-11-27
- Observed: task 2 — run-a-board-with-no-public-address-repositories-from-polls
- Learning: store.ReplaceInstallations collects its changes in a map and sorts them by installation ID; the mutant that removed the sort lived in one full clerk mutants run and died in the next, because Go iterates a small map as a rotation of its insertion order, so a test whose items were created in sorted order passes with the sort removed on some runs. A test that lists IDs A, C, B (52817394, 70000301, 61029384) has no rotation that is sorted, so it kills the mutant on every run.
- Apply when: Writing a test of gh-pipeline code that sorts values it collected in a Go map, such as changes, repositories or runs grouped by an ID, or closing a clerk mutants row on such a sort that lived once and died once

## A store method that deletes the rows its list leaves out is a Replace, not a Keep
- Type: convention
- Recorded: 2026-11-27
- Observed: task 2 — run-a-board-with-no-public-address-repositories-from-polls
- Learning: In store.Store, Keep names a write of the rows that the caller gives (KeepCommit, KeepRun, KeepOpenPullRequest); the audit raised KeepInstallations because it also deleted each installation and repository that the list left out, with a cascade to commits, runs and pull requests, and the run renamed it ReplaceInstallations. Name such a method Replace<Rows>, or Delete<Rows>Except as DeletePullRequestsExcept does, so that a caller sees the delete in the name.
- Apply when: Planning or naming a method of store.Store that makes the store hold exactly a list that a poll or a backfill read, such as the open pull requests, the runs or the deployments of a repository in the poll mode

## A poll-mode change makes statements of docs/server.md false that were true only with webhooks
- Type: recurring-finding
- Recorded: 2026-11-27
- Observed: task 4 — run-a-board-with-no-public-address-repositories-from-polls
- Learning: The docs task of repositories-from-polls changed the sections that its criteria named, and the audit found two other statements that the poll mode made false: that a renamed repository keeps its old name in the store (The Work of a Delivery, The Page of a Repository), and that the log line of a poll is the line of every installation delivery. Before the docs task of a poll-mode deliverable ends, search docs/server.md for what the store keeps, from deliveries or webhooks, and give each statement its mode.
- Apply when: Planning or writing the docs task of a deliverable that adds or changes a poll of the poll mode of gh-pipeline, such as changes-from-polls or polls-within-the-rate-limit

## clerk mutants --since-last-run reads no change to test files, so a new test closes a caller gap only in a full run
- Type: constraint
- Recorded: 2026-11-27
- Observed: run-a-board-with-no-public-address-repositories-from-polls
- Learning: After the audit, two board tests were added to close CALLER GAPS rows of internal/server; clerk mutants --since-last-run exited 3 because no source file changed, and the rows of the last run stood until a full clerk mutants --base <base> run, about 10 minutes for this branch. A lived row that a new test kills closes with clerk mutants --id <id>; a caller gap needs the full run, or an accept.
- Apply when: Closing a CALLER GAPS row or a lived row of clerk mutants in gh-pipeline by adding tests only, above all after the audit step, when the run must still pass clerk audit accept

## GitHub lists a re-run at the place of its first attempt
- Type: constraint
- Recorded: 2026-11-27
- Observed: task 4,5 — run-a-board-with-no-public-address-changes-from-polls
- Learning: A re-run of a workflow run keeps the created_at of its first attempt, so GET /actions/runs lists it at its old place, not among the newest runs (checked live on cli/cli). A poll of the newest 100 runs does not see a new attempt of an older run. The poll mode also reads status=in_progress for that reason, and a re-run of an old run that waits in the queue, or that starts and ends between two passes, still does not show; docs/server.md says so.
- Apply when: Planning or changing a poll or a read of the runs of a repository in gh-pipeline that must show a new attempt of a run, such as the poll mode or the pace of the polls

## A 304 answer of GitHub costs no call of the rate limit
- Type: constraint
- Recorded: 2026-11-27
- Observed: task 1 — run-a-board-with-no-public-address-changes-from-polls
- Learning: A conditional GET with If-None-Match that GitHub answers with 304 does not lower X-RateLimit-Remaining (checked live with gh api on cli/cli). The ETag of a list changes when any item of it changes. GET /repos/{o}/{r}/commits/HEAD with the quoted SHA before in If-None-Match (go-github GetCommitSHA1) answers 304 while the default branch does not move, and 409 for an empty repository.
- Apply when: Planning reads of the poll mode of gh-pipeline, the pace of the polls within the rate limit of an installation, or a criterion that counts calls against the rate limit

## clerk fixup puts a fix on the newest commit that touched its file, also new code for a later task
- Type: constraint
- Recorded: 2026-11-27
- Observed: run-a-board-with-no-public-address-changes-from-polls
- Learning: clerk fixup mark picks the target commit from the files of the fix. An audit fix that adds new code to a shared file, such as a new Store method in store.go or a new read in client.go, then lands in an earlier task that touched the file, not in the task whose code calls it. The run-verifier found Store.KeepPush in the commit of task 2 and ClosedPullRequestsIfChanged in the commit of task 4. Pass --onto the commit of the caller. To move a part that landed wrong, mark two fixups: one that takes the hunks out (git apply -R of those hunks) onto the wrong commit, and one that puts them back onto the right commit.
- Apply when: Marking fixups with clerk fixup after audit or design-check fixes in gh-pipeline that add a method to store.go, client.go or another file that more than one task changed

## clerk mutants accept takes only the rows of the last clerk mutants run
- Type: constraint
- Recorded: 2026-11-27
- Observed: run-a-board-with-no-public-address-changes-from-polls
- Learning: clerk mutants accept refuses a key that is not a row of the last clerk mutants run, also a row that a direct mutants run found. When clerk mutants stops at its limit and a direct run (GOFLAGS=-tags=unit mutants run --base <base> --tags unit --workers 10 --caller-gaps --only <file>) gives the verdicts, put each row of the direct run that stays, with its reason, in the reason of the key 'incomplete run <at>'. The <at> is the at field of .git/clerk/runs/<run>/mutants.json; a clerk mutants --id run does not change it.
- Apply when: Closing the mutants rows of an implement run in gh-pipeline after a direct mutants run, before clerk audit accept

## The shell has noclobber, so > does not write over a file
- Type: constraint
- Recorded: 2026-11-27
- Observed: run-a-board-with-no-public-address-changes-from-polls
- Learning: The zsh of this machine sets noclobber. A redirect with > to a file that exists fails, and a command such as clerk mutants >file then does not run at all. Write over a file with >|. A script that git or clerk runs with /bin/sh uses BSD sed, where -i takes a suffix: use perl -pi -e in such a script.
- Apply when: Redirecting the output of a command to a file that can exist, such as a scratchpad report of mutants or of the suite, or writing a GIT_SEQUENCE_EDITOR or GIT_EDITOR script

## A server test must not count the stop lines of the backfill after a mark
- Type: recurring-finding
- Recorded: 2026-11-27
- Observed: task 5 — run-a-board-with-no-public-address-changes-from-polls
- Learning: A keep that marks a repository to backfill can mark it before the backfill loop runs its first pass at start, so the backfill can run, and log its stop, twice. A test that counts 'the backfill of a repository stopped' was flaky under load. Count the log line of the keep that marked the repository, and require only that the stop line shows.
- Apply when: Writing a test of internal/server that checks how often the poll, the worker or the backfill marks a repository to backfill

## A pace of polls by a rate limit leaves out the calls of the first read of each repository
- Type: pattern
- Recorded: 2026-11-28
- Observed: task 3 — run-a-board-with-no-public-address-polls-within-the-rate-limit
- Learning: A rule that sizes the next wait from the calls of the last pass (T x N / M) waits minutes after a start, because the first read of a repository asks with no ETag and counts every list. The audit found two weaker forms: leaving out the first pass of an installation, which a pass that a used-up limit or a store error ends early uses up. repositoryPoller adds the calls of the first read of each repository to its installation and leaves them out of the count; a first read that fails stops early, and the next pass counts the rest.
- Apply when: Planning or building a poll of gh-pipeline that waits by a rate limit, such as the local mode of US-019 with the token of gh, a poll of deployments, or a change to github.Pace or the count of the calls of a pass

## Each installation of the poll waits for its own next pass
- Type: pattern
- Recorded: 2026-11-28
- Observed: task 3 — run-a-board-with-no-public-address-polls-within-the-rate-limit
- Learning: The plan of polls-within-the-rate-limit made the poll wait the longest wait of all installations before one pass of every repository, and the audit showed that one installation with a used-up limit then stops the boards of every other installation for up to an hour. Each installation now has its own time for its next pass (polledInstallation.nextPassAt); a pass reads only the installations whose time came, and the loop waits until the first of those times, at least 15 seconds.
- Apply when: Decomposing or designing a poll, a backfill or another job of gh-pipeline that reads the repositories of more than one installation or token and waits by a limit of each, such as the local mode with several hosts

## clerk fixup cannot fold a new file or a new message into a task commit
- Type: constraint
- Recorded: 2026-11-28
- Observed: run-the-board-on-my-own-machine-with-my-gh-login-repositories-named-at-the-start
- Learning: clerk fixup mark refuses a file that no commit of the run touches, such as a new type that a design check asks for, and clerk fixup replay folds only fixup! commits, not amend! commits. Make the commit by hand: git commit --fixup=<sha> for files, and for a message GIT_EDITOR="/bin/cp -f <file>" git commit --fixup=reword:<sha> with a file whose first line is 'amend! <old subject>' (git refuses -F with --fixup); then GIT_SEQUENCE_EDITOR=true git rebase --autosquash <base> and check that the tree did not change. An audit fix that removes a method or changes a rule leaves false each task message that names it (HoldsInstallations in the named repositories); git commit-tree -S <tree> -p <new parent> -F <message> for each commit of the run, with the author and committer of the old commit, then git update-ref of the branch, rewrites the messages and keeps every tree.
- Apply when: Folding design-check or audit fixes that add a new file, or rewording the message of a task commit that is not HEAD, in an implement run of gh-pipeline, above all after audit fixes that remove or rename a name that a task message names
## clerk finish of the last task refuses an exported method of an interface that only the standard library calls
- Type: constraint
- Recorded: 2026-11-28
- Observed: task 4 — run-the-board-on-my-own-machine-with-my-gh-login-token-that-gh-holds-now
- Learning: At the last task, clerk finish refuses each exported name that nothing outside its package uses, also RoundTrip of an unexported http.RoundTripper (callCounter, rateLimitStopTransport, sessionTransport in internal/github), a method of an exported interface whose only caller is in its package while another package implements it (SessionHost of poll.Clients), and a field of a template data type that only html/template reads (viewerHeader.TokenProblem of internal/server). So a docs-only last task was refused twice for Go code of earlier tasks. Answer each with clerk design note <name> naming the interface or the template; each note then gets its own design check, and one reviewer can take all the notes of one kind.
- Apply when: Adding to gh-pipeline an unexported type that implements a standard interface, such as an http.RoundTripper or an error, a method of an interface that a type of another package implements, or an exported field of a template data type, in a run whose last task changes no Go
## A test of the local mode of internal/server sends its request to http://127.0.0.1:8080
- Type: constraint
- Recorded: 2026-11-28
- Observed: task 4 — run-the-board-on-my-own-machine-with-my-gh-login-local-mode-on-the-loopback-address
- Learning: In the local mode, Server.ServeHTTP answers 403 to each request whose Host header is not a loopback address, and httptest.NewRequest sends the host example.com, so a test of a board with no public address names an absolute target such as http://127.0.0.1:8080 (atLoopback in local_viewer_test.go) or sets request.Host; otherwise each page and stream answers 403 and the assertion fails far from the cause.
- Apply when: Writing a test of internal/server that sends a request to a board in the local mode (a server.Config with no public address), or a helper that builds such a request or opens its stream

## The viewers interface of internal/server answers for the viewer, and the list finds the repository of a path
- Type: pattern
- Recorded: 2026-11-28
- Observed: task 2 — run-the-board-on-my-own-machine-with-my-gh-login-local-mode-on-the-loopback-address
- Learning: The design check of viewers found two faults in the planned shape: a method that reads only the request and a list (which repository the path names) made each implementation copy it, and one list method that answered both a page and the stream needed a flag. viewers now has headerOf, listOrAskToSignIn (pages), listOrRefuse (the stream) and canRead, and the lookup is repositoryList.namedBy; signIns and localViewer implement it.
- Apply when: Planning or building a view, a stream or a mode of internal/server that gets the repositories of a request through viewers, such as the repositories named at the start, the token of gh, or a page of the local mode that tells of a refused token

## A serve test of a fixed default port holds the port and expects the listen error
- Type: pattern
- Recorded: 2026-11-28
- Observed: task 5 — run-the-board-on-my-own-machine-with-my-gh-login-local-mode-on-the-loopback-address
- Learning: The local mode of serve listens on 127.0.0.1:8080 by default; root_test.go checks that default by a net.Listen on 127.0.0.1:8080 first, with its error ignored, and expects exit 1 with 'the server cannot listen on 127.0.0.1:8080', so the test gives the same result whether the port is free or another process holds it, and never runs a board on a fixed port. useServeEnv also points HOME and XDG_CACHE_HOME at a temporary folder, so no serve test writes to the cache folder of the account.
- Apply when: Writing a test of internal/cli for a default of gh-pipeline serve that is a fixed port or a folder of the account, such as the listen address or the data folder of the local mode

## A token that cannot read a repository gets a 404 or a 403 that is not a rate limit
- Type: constraint
- Recorded: 2026-11-28
- Observed: task 4 — run-the-board-on-my-own-machine-with-my-gh-login-repositories-named-at-the-start
- Learning: GitHub answers 404 for a repository that the token cannot see, and 403 with no rate-limit headers when a policy of the organization refuses the token: SAML single sign-on, an IP allow list, or a fine-grained token with no grant. github.Client.explain gives ErrNotFound for the 404, ErrForbidden for that 403 and ErrTokenRefused for a 401; the breakdown of the named repositories listed only the 404 for 'the token cannot read a repository', and the match-request step found the 403 gap.
- Apply when: Planning a criterion, a message or an error branch of gh-pipeline for a token that cannot read a repository, such as a refusal at the start of serve, a page that tells of a refused token, or a mapping in github.Client.explain

## The checks of serve that need no GitHub run before serve reads GitHub
- Type: convention
- Recorded: 2026-11-28
- Observed: task 4 — run-the-board-on-my-own-machine-with-my-gh-login-repositories-named-at-the-start
- Learning: In the local mode, serve calls server.Config.CheckLocalMode (app.json in the data folder, a listen address that is not a loopback address) before it reads the repositories from GitHub, and server.New calls it again. The audit found that a read before those checks gave an operator who forgot the address a message about gh and not the message that the board needs its address (medium, runtime).
- Apply when: Adding a read of GitHub or of the token of gh to the start of gh-pipeline serve, or a new refusal of server.New in the local mode

## A serve test that expects the start to stop listens on an address that the test holds
- Type: pattern
- Recorded: 2026-11-28
- Observed: task 4 — run-the-board-on-my-own-machine-with-my-gh-login-repositories-named-at-the-start
- Learning: run in internal/cli/root_test.go calls cli.Run with a context that never ends, so a mutant that lets serve start the board makes the test wait until the time limit of clerk mutants: 15 rows came back TIMED OUT. The refusal tests of serve pass heldAddress(t), so such a mutant fails at once with 'cannot listen' and leaves the data folder that the test checks with NoDirExists.
- Apply when: Writing a test of internal/cli that expects gh-pipeline serve to stop before the board starts, or closing TIMED OUT rows of clerk mutants on serve

## GitHub gives a 401 answer the rate limit of a request with no token
- Type: constraint
- Recorded: 2026-11-28
- Observed: task 3 — run-the-board-on-my-own-machine-with-my-gh-login-reads-within-half-the-rate-limit
- Learning: When GitHub refuses a token with 401, the X-RateLimit headers of the answer are those of a request with no token (a limit of 60), not of the token. A record of the rate limit that reads the headers of every answer then stops at 30 calls left and hides the token refusal behind a rate-limit refusal; github.RateLimitStop skips the headers of a 401. The audit of reads-within-half-the-rate-limit found it with a fake; nobody checked the headers of GitHub live.
- Apply when: Reading the X-RateLimit headers of the answers of GitHub in gh-pipeline, such as RateLimitStop, a pace of the poll, or a read of the token of gh again after a refusal

## At one half of the limit, the poll of the local mode shows a change within 60 seconds only while a pass counts about 40 calls or fewer
- Type: constraint
- Recorded: 2026-11-28
- Observed: run-the-board-on-my-own-machine-with-my-gh-login-reads-within-half-the-rate-limit
- Learning: The pace waits T x N / M after a pass that counted N calls, with M calls above the unused share: at the start of an hour with 5,000 calls and one half unused, that is about 1.44 seconds for each counted call. So the 60-second criterion of US-019 holds only while a pass of all repositories of the local mode counts about 40 calls or fewer (about 8 for each of 5 repositories); above about 31 calls the wait passes 45 seconds and the log says so. A test of the 60 seconds with one repository and a full limit, as in reads-within-half-the-rate-limit, waits 15 seconds and measures a proxy.
- Apply when: Planning or testing a criterion that a change shows within a time in a mode whose poll leaves a share of a rate limit unused, such as the local mode of US-019, or answering how many active repositories the local mode can show within 60 seconds

## In zsh, PIPESTATUS is empty, and task test:unit reads the test cache
- Type: constraint
- Recorded: 2026-11-28
- Observed: run-the-board-on-my-own-machine-with-my-gh-login-reads-within-half-the-rate-limit
- Learning: The shell of the runs is zsh, where ${PIPESTATUS[0]} is empty, so a suite log that ends with clerk_exit= from it carries no exit code; run the capture with bash -c '... | tee "$1"; echo "clerk_exit=${PIPESTATUS[0]}" >> "$1"' _ <log>. A second task test:unit at the same tree takes under a second from the Go test cache; pass -- -count=1 for a receipt that ran each test.
- Apply when: Capturing the suite for clerk receipt in gh-pipeline, at the suite step or after audit fixes

## The test of the installations at start in the poll mode fails about once in 30 under -race
- Type: constraint
- Recorded: 2026-11-28
- Observed: run-the-board-on-my-own-machine-with-my-gh-login-reads-within-half-the-rate-limit
- Learning: TestServer/run/'a board in the poll mode keeps at start each installation that GitHub lists for the App, and each new run of a commit that the store holds' failed 1 time in 30 with -race -count=30 at 9174e71, before reads-within-half-the-rate-limit, and 2 in 20 on that branch: it can see one installation of two. It is not a defect of a run that does not touch the installation poller.
- Apply when: A run of gh-pipeline sees that test fail once in task test:unit or under -race, above all when its change does not touch internal/poll/installation_poller.go

## Give one reviewer the design prompts of every note of one change
- Type: pattern
- Recorded: 2026-11-28
- Observed: run-the-board-on-my-own-machine-with-my-gh-login-reads-within-half-the-rate-limit
- Learning: A rename that a design check asks for needs a note for the planned name, the new type and each renamed satellite type, and clerk step then asks for one design check for each note (D2, D3 and D4 for UnusedShare to RateLimitStop). One semantic-reviewer that reads all their prompts judged the three notes in one pass, and clerk step done design-check closed each.
- Apply when: clerk step asks for more than one design check for notes that record one rename, move or split in gh-pipeline

## Name a planned type for what it does, not for the value that it is made with
- Type: pattern
- Recorded: 2026-11-28
- Observed: run-the-board-on-my-own-machine-with-my-gh-login-reads-within-half-the-rate-limit
- Learning: The plan of reads-within-half-the-rate-limit named the type that stops the reads at a share of the limit UnusedShare, the word of its list for the fraction, so the design check of the first task that declared it found one word for two concepts; the rename to RateLimitStop cost a fold and three more design checks. A planned type that holds state and acts on a value, such as a stop at a share or a pace, takes the name of what it does.
- Apply when: Decomposing a story of gh-pipeline and writing the types and the words of its design.yaml, above all a type made from one value of the word list, such as a share, a limit or a host

## A reply of clerk audit run that a pipe cuts still has its report in audit.json
- Type: constraint
- Recorded: 2026-11-28
- Observed: run-the-board-on-my-own-machine-with-my-gh-login-reads-within-half-the-rate-limit
- Learning: clerk audit run piped through tail keeps only the last lines of the reply, and the first findings are gone; the whole report of the round stays in .git/clerk/runs/<run>/audit.json under .live.report until clerk audit round records it, so jq '.live.report' writes the file that clerk audit round --report takes.
- Apply when: Running clerk audit run in gh-pipeline, or a reply of it that lacks findings

## Rename a word across the commits of a run with git filter-branch, and run gofmt in the same filter
- Type: pattern
- Recorded: 2026-12-03
- Observed: task 6 — see-which-run-holds-the-concurrency-group-that-a-run-waits-for-group-names
- Learning: A design-check rename that touches lines of several task commits (Refused, then CannotRead, then TokenProblem over session.go, the server files, the templates and the tests) folds into each commit at once with FILTER_BRANCH_SQUELCH_WARNING=1 git filter-branch -f --tree-filter '<a perl -pi script over the changed files>' --msg-filter '<perl>' <base>..HEAD, then git update-ref -d refs/original/refs/heads/<branch>: each commit keeps its own lines, and no replay conflicts. The tree filter must also run $(mise which gofmt) -w, because a longer name changes the alignment of a struct: the first rename left session.go and sign_in.go unformatted, and only a later design check saw it. The filter runs /usr/bin/sed, the BSD sed of macOS, not the GNU sed of the shell: in group-names, sed -i 's/a/b/' file there took the script as a backup suffix and changed nothing; use perl -pi or /opt/homebrew/bin/gsed. The same filter can split a file across the commits (details-panel: details.go into run_details.go and job_details.go): a python -I script cuts the file at the first declaration of the second group, writes each part with the imports that it uses, and removes the old file, and each task commit then touches only its own part; a plain rename of a file is /bin/mv -f in the filter (group-names: expression.go to values.go). Stash the uncommitted work first, and build and test each commit in a temporary worktree after the rewrite.
- Apply when: Renaming an identifier, a test name, an HTML id or a file that several task commits of a gh-pipeline run added or use, or splitting a file that several task commits changed, above all after a design check or as an audit fix
## The HTTP client of serve keeps the unix socket of the gh config, and a test of an http hop names a host under .invalid
- Type: constraint
- Recorded: 2026-11-28
- Observed: task 2 — run-the-board-on-my-own-machine-with-my-gh-login-token-that-gh-holds-now
- Learning: serve gives the board of the local mode an HTTP client with no token, so it cannot use go-gh's api.NewHTTPClient, which adds a token of its own and reads one when it gets none. transportOfGH in internal/cli/session.go reads http_unix_socket from the gh config, as go-gh does, and the serve tests reach their fake GitHub only through that socket. A test of a redirect to an http address names a host under .invalid: a transport that dials outside the socket then fails, while a redirect to http://codeload.github.com reached the real network and let a mutant that removed DialContext live.
- Apply when: Changing the HTTP client or the transport of gh-pipeline serve, or writing a serve test in internal/cli of a redirect or of a host other than api.github.com

## Refused names only a 401 in gh-pipeline, and the state of a refused or missing gh token is a token problem
- Type: convention
- Recorded: 2026-11-28
- Observed: task 2 — run-the-board-on-my-own-machine-with-my-gh-login-token-that-gh-holds-now
- Learning: The state 'GitHub refuses the token of gh, or gh holds none' is github.Session.TokenProblem (reason, found), viewerHeader.TokenProblem and the page part #token-problem. 'Refused' names only a token that GitHub answers with 401 (ErrTokenRefused, ErrUserTokenRefused) and a refusal of the rate-limit stop (RateLimitRefusal), and 'read' names the reads of the token from gh (Config.ReadToken, readAt) and viewers.canRead. The plan of token-that-gh-holds-now called the state Refused, and two design checks renamed it twice, each time over three task commits.
- Apply when: Planning or naming a state, a field, a message or a page part of gh-pipeline about the token of gh or of a viewer, such as a page that tells of a token problem, or a design.yaml of the local mode

## The list / of the board follows no updates
- Type: constraint
- Recorded: 2026-11-28
- Observed: task 2 — run-the-board-on-my-own-machine-with-my-gh-login-token-that-gh-holds-now
- Learning: Only the page of a repository and the page of a commit follow the stream of updates (/repositories/{owner}/{name}/updates). / has no stream, so a criterion that an open page shows a change with no reload holds for / only after a reload. token-that-gh-holds-now planned 'an open page shows the message' for every page, the audit raised / as a medium runtime finding, and the orchestrator chose to keep / with no stream; a live / is a follow-up that needs a stream of its own.
- Apply when: Planning a criterion of gh-pipeline that a change shows on an open page with no reload, such as a token problem, a new repository or a message of the board, or adding a stream to /

## A reader of the gh token that runs gh at each read is not low certainty by itself
- Type: recurring-finding
- Recorded: 2026-11-28
- Observed: task 3 — run-the-board-on-my-own-machine-with-my-gh-login-token-that-gh-holds-now
- Learning: token-that-gh-holds-now called the task low certainty because go-gh reads its config once in a process and gh after a logout was not checked live. The task went green on the first try with a clean lint: a shell script at GH_PATH (useGH in internal/cli/root_test.go) prints one token for each run and records its arguments, and auth.IsEnterprise gives the variables of go-gh. The live behaviour of gh is a check for the person, not a reason to call the code low certainty.
- Apply when: Assessing the certainty of a task of gh-pipeline that runs gh or reads the token of gh, such as a reader of the token, gh auth token, or the variables GH_TOKEN and GH_ENTERPRISE_TOKEN

## A view whose column fails on one row kills the rows.Err mutant of a store read
- Type: pattern
- Recorded: 2026-11-29
- Observed: task 2 — us-018-branch-selector
- Learning: SQLite can fail between two rows of one query: rename the table, then create a view with its name whose column is CASE WHEN id = <a later row> THEN json('not json') ELSE <column> END. The query returns the first row and fails on the next, so rows.Err gives the error, and a test kills the ERROR_REMOVE mutant of rows.Err (store.Deployments, see-which-commit-is-live-in-each-environment). Earlier runs accepted that row with the reason that no test can make SQLite fail between two rows, and that reason is false. This works only for a query that streams: a window function, or an ORDER BY that no index gives, makes SQLite compute every row at the first step, which QueryContext of modernc runs, so the view fails the query and the rows.Err mutant lives (matrix-values-of-deploy-jobs read the workflow files in a second query for this reason). An ORDER BY of two terms whose first term an index of the renamed table gives still streams through the view: put the CASE on the column of the last term, and keep a third row with another value of the first term between the row that reads and the row that fails. SQLite then sorts each group of one first-term value apart (EXPLAIN QUERY PLAN says USE TEMP B-TREE FOR LAST TERM OF ORDER BY) and returns the first group before it reads the failing row (store.OtherBranchesWithRunsSince, branch-selector). With only two rows, it reads the failing row to close the first group, and the query fails at the first step.
- Apply when: Closing a clerk mutants row on rows.Err of a read of internal/store, or on a Scan that a later step fails anyway; put the columns that a later step parses first in the select, so that a failed Scan of a later column reaches the caller, and keep the read free of a window function or an unindexed ORDER BY, or give it an index for the first term of its ORDER BY
## A backfill read for each item of a GitHub list needs a bound and an order
- Type: recurring-finding
- Recorded: 2026-11-28
- Observed: task 4 — see-which-commit-is-live-in-each-environment-environments-page
- Learning: The plan of environments-page read the deployments of every environment that GitHub lists, at 1 call and up to 10 status calls each, and the audit reproduced a backfill that never ends: a repository with about 2,000 environments (one for each pull request) used all calls above the stop at one half each hour and started again. The fix reads at most 50 environments, those of the 100 newest deployments first, and logs read and left_out. Every other part of the backfill already had a fixed bound.
- Apply when: Decomposing a story of gh-pipeline whose backfill, poll or keeper reads GitHub once for each item of a list that GitHub gives with no size bound, such as environments, branches, deployments or check runs; write the bound, the order and the log line as criteria

## GitHub matches environment names with no regard to case
- Type: constraint
- Recorded: 2026-11-28
- Observed: task 1 — see-which-commit-is-live-in-each-environment-environments-page
- Learning: GitHub treats Production and production as one environment, and a deployment record keeps the spelling that its creator gave. pipeline.Environments groups and sorts by Deployment.environmentKey (strings.ToLower), and a row takes the name of its newest deployment; the plan grouped by the exact name and gave two rows, and the audit raised it. The store keeps and trims deployments by the exact spelling, and the backfill reads each spelling, because nobody checked whether the environment= filter of the deployments API ignores case.
- Apply when: Grouping, keying, deduplicating or matching by the name of an environment in gh-pipeline, such as the rows of the environments page, the live deployment of each matrix value (US-014), a poll of the deployments of an environment, or a store column or index of environment names

## A new page or table of the board makes the lists of docs/server.md short
- Type: recurring-finding
- Recorded: 2026-12-02
- Observed: task 5 — us-028-failed-reads-note
- Learning: docs/server.md has sentences outside the section of a feature that list every page, every table, every source or every cause of an update: which pages show the token problem of gh, which parts an update changes, which pages follow the updates, what a repository takes with it when it leaves the store or during its backfill, where a commit comes into the store ('a commit comes into the store only from', in The Work of a Delivery), and which stops send no update. The docs task of environments-page changed the sections it named, and audit round 2 found four such lists that left out the environments page or the deployments; live-commits-from-webhooks left the list of commit sources without the commit of a live deployment; failed-reads-note left 'A backfill of a branch that stops sends no update' in The Backfill of a Branch after a failed read started to send the update of the note. The precedent lens of the audit gives no lens docs/server.md (277 lines over the shared budget), so no lens reads those lists.
- Apply when: Writing or planning the docs task of a story of gh-pipeline that adds a page, a part of a page, a table of the store, a part that a repository takes with it, a new path that keeps commits, or a new cause of an update; search docs/server.md for 'the page of each', 'only the local mode shows', 'sends no update', 'takes its commits', 'keeps no commits' and 'comes into the store only' before the commit
## A helper of the fake GitHub of internal/server is a method in setup_test.go
- Type: pattern
- Recorded: 2026-11-28
- Observed: task 4 — see-which-commit-is-live-in-each-environment-environments-page
- Learning: The plan of environments-page built the answers of new reads with fakeGitHub.answer to keep setup_test.go out of the change, the build wrote a free helper answerDeploymentsOf in backfiller_test.go, and the audit moved it to setup_test.go as the method fakeGitHub.answerDeployments with the request helpers beside it. No commit of the run touched setup_test.go, so clerk fixup mark refused the fix and it needed git commit --fixup=<sha> by hand. A helper that answers a GitHub read always answers it; a test that needs a 404 asks for it with answer(), not with a nil argument.
- Apply when: Planning or building tests of internal/server for a new read of github.Client whose answers more than two tests need, such as the reads of the deployments or a new list of the poll; put setup_test.go in the affected files of that task

## A removal of commits in a keep removes only the rows that the keep orphans
- Type: recurring-finding
- Recorded: 2026-11-28
- Observed: task 2 — see-which-commit-is-live-in-each-environment-commits-of-live-deployments
- Learning: Task 2 first made the trim of KeepDeployments run the general removal of commits off the default branch that no open pull request and no deployment names; that also removes the head commit of a merged pull request that waits for its push, which a deployment_status keep of the worker would then delete. The trim now removes only the commits of the deployments that it trims (unneededCommitsOfTrimmedDeploymentsStatement), and a store test pins that a merged head commit stays.
- Apply when: Adding a delete of commits, runs or other rows to a keep method of store.Store, such as a trim, a replace or a cleanup after a keep, in a store that other flows (pull requests, pushes, deployments) also write

## A trigger that spoils a row for a server test must spoil it on update too
- Type: pattern
- Recorded: 2026-11-28
- Observed: task 3 — see-which-commit-is-live-in-each-environment-commits-of-live-deployments
- Learning: The start of a board and the installation delivery can each start a backfill, so a backfill that stopped can run again at once; its upsert repairs a row that an AFTER INSERT trigger spoiled, the second backfill finishes, and an assertion that the repository needs a backfill again fails (1 in about 200 runs). Pair the AFTER INSERT trigger with an AFTER UPDATE OF <column> trigger WHEN NEW.<column> is not the spoiled value, or refuse the write with BEFORE INSERT and RAISE.
- Apply when: Writing a test of internal/server that makes a read of the store fail with a SQLite trigger during a backfill and then checks that the repository needs a backfill again

## A compare of a commit with a tag or a SHA answers identical
- Type: constraint
- Recorded: 2026-11-28
- Observed: task 1 — see-which-commit-is-live-in-each-environment-commits-of-live-deployments
- Learning: Checked live on cli/cli in 2026-11: GET compare/{sha}...{ref} answers identical for a ref that is a tag (v2.0.0 or refs/tags/v2.0.0) or the SHA itself, so a count of commits behind for the ref of a deploy that is not a branch reads as Up to date. pipeline.Deployment.CommitsBehindBranch gives a count only for a ref that is a branch: not empty, no refs/ prefix (the client takes refs/heads/ out), and not a full SHA; a tag or a SHA that GitHub gives as a short name still looks like a branch.
- Apply when: Reading or showing the commits behind of a deployment in gh-pipeline, such as a count again after a push to a branch (live-commits-from-webhooks), a poll of the newest commit of a branch, or a mark of the commit list

## A store test of a write-lock race runs in testing/synctest
- Type: pattern
- Recorded: 2026-11-28
- Observed: task 2 — see-which-commit-is-live-in-each-environment-commits-of-live-deployments
- Learning: holdWriteLockWith (internal/store) takes the write lock with a statement and commits after a wait; inside synctest.Test both that wait and the busy wait of SQLite sleep on the fake clock, so the test takes about 10 ms instead of the real wait, and it still fails when the check moves outside writeLocked (checked by hand on KeepDeployedCommit). The audit raises a store test that waits 300 ms of real time under the rule no-real-clock.
- Apply when: Writing a test of internal/store that another connection changes rows while a keep waits for the write lock, such as a guard inside writeLocked

## Each delivery kind of the worker needs a test of a store error at the mark to backfill
- Type: recurring-finding
- Recorded: 2026-11-28
- Observed: task 1,2 — see-which-commit-is-live-in-each-environment-live-commits-from-webhooks
- Learning: worker_test.go holds, for each delivery kind that reads GitHub, a test that GitHub refuses a read, a trigger refuse_backfills makes the mark to backfill fail, the worker tries the delivery again, and the repository is marked when the store works again (workflow_run, push, pull_request). live-commits-from-webhooks left it out for deployment_status and for the read of commits behind after a push, and the audit raised both as medium: a keep that drops the error of markToBackfill passes the suite, and the KILLED row that removes the call does not pin the error.
- Apply when: Planning or building a new delivery kind, or a new read of GitHub in a keep, of the worker or the poll of internal/server that marks a repository to backfill after a refusal

## A mutant that leaves a delivery unworked times out in the tests of the worker
- Type: constraint
- Recorded: 2026-11-28
- Observed: task 1,2 — see-which-commit-is-live-in-each-environment-live-commits-from-webhooks
- Learning: A mutant of worker.work or of a keep method of the worker that returns nil without MarkWorked, or that turns a store error into nil, makes workDeliveries take the same delivery again at once for ever; the goroutine never blocks, the fake clock of testing/synctest stops, and clerk mutants reports TIMED OUT, also with --id. Accept such a row with that reason rather than running it again.
- Apply when: Closing TIMED OUT rows of clerk mutants on internal/server/worker.go, after a change to worker.work or to a keep method of the worker

## In internal/server, mark is taken: a label on a row of the commit list is a chip
- Type: convention
- Recorded: 2026-11-28
- Observed: task 3 — see-which-commit-is-live-in-each-environment-live-commits-from-webhooks
- Learning: The word mark already names markToBackfill, Store.MarkWorked and the marked row of the selected commit (markedRows, aria-current). The plan of live-commits-from-webhooks named the Live label of a row a live mark (LiveMark), and the audit raised it under one word for one concept; the code now says LiveChip, as the CSS class chip does, and docs/server.md says Live chip.
- Apply when: Naming a field, a helper, a test or a docs word for a label, a badge or a tag on a row of a page of internal/server, or planning such a word in a design.yaml

## A keeper method of internal/server is named for what the store keeps
- Type: convention
- Recorded: 2026-11-28
- Observed: task 2 — see-which-commit-is-live-in-each-environment-live-commits-from-webhooks
- Learning: KeepRun, KeepJob, KeepPush, KeepPullRequest and KeepDeployment take a github.*Change and name the thing that the store keeps, not the change type. The plan named the keep of a push to a branch KeepBranchChange, and the audit raised it, because the method keeps the commits behind of live deployments; it is now KeepCommitsBehind(ctx, github.BranchChange).
- Apply when: Naming a new method of keeper or of poll.Keeper in internal/server or internal/poll, or planning one in a design.yaml

## Prove that a keep sends its update before a read of GitHub with holdingGitHub
- Type: pattern
- Recorded: 2026-11-28
- Observed: task 1 — see-which-commit-is-live-in-each-environment-live-commits-from-webhooks
- Learning: To show that the open pages get an update before the reads of GitHub, serve the board on a holdingGitHub that holds one read of the path (for example /commits/<sha>), wait for its arrived channel, and require the update on the stream while the read waits; then close release and require one more update after it. TestWorker/deployment_status does this for KeepDeployment.
- Apply when: Testing that a keep of the worker or the poll of internal/server sends an update before, or after, its reads of GitHub, such as KeepDeployment in the poll mode

## GitHub answers commits/heads/{branch} with 422 for a branch that it does not hold, and counts the 422 against the rate limit
- Type: constraint
- Recorded: 2026-11-28
- Observed: task 1,4 — see-which-commit-is-live-in-each-environment-live-commits-from-polls
- Learning: Checked live on cli/cli on 2026-11-29: GET /repos/{o}/{r}/commits/heads/{branch} with the media type application/vnd.github.sha gives the SHA, also for a branch with a slash; the quoted SHA in If-None-Match gives 304; a missing branch gives 422 'No commit found for SHA', and each 422 lowers X-RateLimit-Remaining by one, as a 200 does. So a read of a deleted branch costs a call at each pass: the poll of the live deployments reads such a branch no more until the next start, and reads a 404 as a refused read of the repository.
- Apply when: Reading a branch, a ref or another item of GitHub that someone can delete, in a poll, a pace or a backfill of gh-pipeline, or a criterion that says that a missing item costs no call

## A poll that finds new items by an ID above the newest held one reads them all before any keep and keeps them oldest first
- Type: recurring-finding
- Recorded: 2026-11-29
- Observed: task 2 — see-which-commit-is-live-in-each-environment-live-commits-from-polls
- Learning: The plan of live-commits-from-polls kept the new deployments of one answer newest first, and the audit reproduced a high defect: a refused status read, a store error or a stop in the middle left the newer ones in the store, so the next pass counted the older ones as not new and never kept them. The fix reads every status of the answer before any keep and keeps them oldest first. Since rows-of-matrix-values the pass keeps each of them, also one older than a newer success of its environment, because that one can be the live deployment of another matrix value; so N new successes of one environment in one pass cost N compares.
- Apply when: Decomposing or building a poll, a backfill or a keep of gh-pipeline whose rule of a new item is an ID or a time above the newest one that the store holds, such as deployments, runs, pull requests or check runs

## After audit folds, build and test each commit of the run in a scratch worktree before the land
- Type: pattern
- Recorded: 2026-11-28
- Observed: see-which-commit-is-live-in-each-environment-live-commits-from-polls
- Learning: In live-commits-from-polls, two audit fixes that folded into earlier task commits used a test helper and a variable that later commits added, so the test package of two commits did not compile; the suite at HEAD was green and clerk verify passed, and only run-verifier found it. Check with git worktree add --detach <scratch> <base>, then for each commit git -C <scratch> checkout and go vet -tags=unit ./... with the tests of the changed packages; fix with git rebase -i and edit stops (GIT_SEQUENCE_EDITOR), where a later commit that holds the same change merges with no conflict and the tree at the tip stays the same.
- Apply when: Folding audit or design-check fixes with clerk fixup into task commits that are not HEAD, in gh-pipeline, above all a fix that uses a test helper, a fixture, a fake answer or a variable of the test

## A story criterion that the page changes when a deployment status changes also covers a later status of a deployment that ended
- Type: recurring-finding
- Recorded: 2026-11-28
- Observed: task 3 — see-which-commit-is-live-in-each-environment-live-commits-from-polls
- Learning: US-013 says 'When a deployment status changes on GitHub, the page changes with no reload'; task 3 of live-commits-from-polls followed only the deployments not ended, so in the poll mode and the local mode a later status of a held success (inactive at the removal of a preview environment, or a failure that a rollback tool writes) never shows, and no start and no finished backfill reads it again. The orchestrator landed it with the limit in docs/server.md. To cover it, a pass also follows the live deployment of each environment: one more read for each environment in a pass, 0 calls on a 304.
- Apply when: Decomposing a poll of gh-pipeline for the statuses of deployments, check runs or other records whose status can change after a final state, or a story criterion that says that a status change shows on a page

## Poll tasks that each add a read to RepositoryPoller make every audit fold ambiguous
- Type: recurring-finding
- Recorded: 2026-11-28
- Observed: task 2,3,4 — see-which-commit-is-live-in-each-environment-live-commits-from-polls
- Learning: Tasks 2, 3 and 4 of live-commits-from-polls each added a read to internal/poll/repository_poller.go and a group to its test, so 4 clerk fixup marks came back ambiguous, two folds conflicted, and one fix stayed its own commit. Put the shared fixtures, fake answers and require helpers of the new groups in the first task that needs them, and plan the later tasks so that they do not edit the functions of the earlier ones.
- Apply when: Decomposing a story of gh-pipeline into tasks that each add a read or a group of tests to internal/poll/repository_poller.go, or another file that one type and one test umbrella hold

## A store rule that keeps one row for each name from a workflow file needs a bound on the names
- Type: recurring-finding
- Recorded: 2026-11-28
- Observed: task 3 — see-the-live-commit-for-each-matrix-value-matrix-values-of-deploy-jobs
- Learning: The trim of matrix-values-of-deploy-jobs kept the newest success of each deploy job name beyond the 100 newest deployments, and the audit reproduced an environment that never trims (medium, runtime): a job name with a value that changes on each run, such as 'Deploy ${{ inputs.version }}', makes each deployment the only one of its name. The fix keeps the newest of only the 100 newest names (GROUP BY job_name ORDER BY max(id) DESC LIMIT 100), so an environment holds at most 200 rows; the breakdown had named no bound.
- Apply when: Decomposing or building a keep, a trim or a cleanup of store.Store that keeps one row for each value of a name or a key that a workflow file or a person sets, such as a deploy job name, a matrix value, a job name or an environment name; write the bound on the number of names as a criterion

## A read-once cache of a keep holds what the read gave, not a mark that the read ran
- Type: recurring-finding
- Recorded: 2026-11-28
- Observed: task 4 — see-the-live-commit-for-each-matrix-value-matrix-values-of-deploy-jobs
- Learning: deployJobs.keep marked each run that it read in a map of bool and took the file of a later deployment of that run from the store; when the first deployment left the store during the reads, its keep wrote nothing, and the later deployment kept its deploy job with no file for good. The cache now holds the github.WorkflowFiles that GitHub gave for each run. Three audit lenses noted the case in passing and none raised it.
- Apply when: Writing a backfill or a keep of internal/server that reads GitHub once for a value that several items of one keep share, such as the run of several deploy jobs, the commit of several live deployments or the head commit of several pull requests, and that takes later items from the store

## A bound on a read for each kept row must grow with the rows that the keep keeps
- Type: recurring-finding
- Recorded: 2026-11-29
- Observed: task 3 — see-the-live-commit-for-each-matrix-value-rows-of-matrix-values
- Learning: rows-of-matrix-values made the backfill keep 10 deployments of each environment (up to 500) and left the bound of 50 deploy jobs that matrix-values-of-deploy-jobs set when the backfill kept 1 or 2 of each; pipeline.Environments counts a deployment whose deploy job is to read in no row, so the oldest environments lost their rows (audit round 1, medium, runtime). The fix gives deployJobs the bound of its caller: 500 for the backfill, 50 for a keep.
- Apply when: Planning or building a change to gh-pipeline that keeps more rows in one backfill, poll or keep (deployments, runs, pull requests), when a later read for each kept row, such as a deploy job, a live commit or a workflow file, has a bound of its own; write the new bound of that read as a criterion

## A rule over a derived view must still see the items that the view drops for data still to read
- Type: pattern
- Recorded: 2026-11-29
- Observed: task 1 — see-the-live-commit-for-each-matrix-value-rows-of-matrix-values
- Learning: pipeline.Environments dropped the deployments whose deploy job is to read before the rule of the status inactive looked for a success in another row, so a new success took the live commit away from every row until the board read its job (audit round 2, medium, runtime). Such a deployment now counts in no row and still counts as a success outside each row.
- Apply when: Writing a rule of internal/pipeline or internal/server that filters out records whose data is not read yet, such as deployments with a deploy job to read or runs with no workflow file, when another rule of the same view reads the whole set, such as a success elsewhere or the newest item

## The store keeps only the newest status of a deployment, so the time of an earlier status is gone
- Type: constraint
- Recorded: 2026-11-29
- Observed: task 2 — see-the-live-commit-for-each-matrix-value-rows-of-matrix-values
- Learning: A deployment that GitHub marked inactive after its success holds only the time of the status inactive, which GitHub wrote at the deploy of another deployment; the environments page showed it as the time of the deploy of the row (audit round 2, medium, runtime). pipeline.Deployment.DeployedAt gives CreatedAt for an inactive deployment.
- Apply when: Showing or computing a time or a duration of a deployment of gh-pipeline from a status that is not its newest, such as the time of the success of an inactive live deployment, the length of a deploy, or a time on a chip or a page

## In an audit, fold the corrections of the branch commits first, and make the commits of untouched files last
- Type: pattern
- Recorded: 2026-11-29
- Observed: see-the-live-commit-for-each-matrix-value-rows-of-matrix-values; us-011-reached-environments
- Learning: clerk fixup refuses a file that no commit of the branch touches, so such a fix is its own commit; in rows-of-matrix-values, two later folds next to the lines of those commits conflicted and had to become commits of their own too (5 fixup marks were ambiguous). Mark and replay each fold of a branch commit before you commit a fix to an untouched file, such as deployment.go, deploy_jobs.go or worker_test.go. The exception is a fold that calls code of the untouched file: in reached-environments a design check moved a rule to the new method Job.Reached in job.go, and the fold of task 3 called it. Then commit the untouched file first, mark the folds, and rebase with a GIT_SEQUENCE_EDITOR script that moves its pick line before the commit that uses it, with --autosquash and --exec of go build and go vet, so each commit builds.
- Apply when: The audit step of an implement run of gh-pipeline whose fixes touch both files of the branch commits and files that no commit of the branch touches, or a fold that clerk fixup replay reports as conflicted

## A backfill that the half of the rate limit stops ends when each try keeps what it read
- Type: constraint
- Recorded: 2026-11-29
- Observed: task 3 — see-the-live-commit-for-each-matrix-value-rows-of-matrix-values
- Learning: A backfill of the local mode that passes one half of the rate limit starts again from the first commit after the reset, but reads no deploy job and no live commit that the store kept before the stop, so the reads that it adds are paid once and the backfill ends (a test of TestBackfiller proves it). A backfill never ends only when each try reads again a part that costs more than the half, as the statuses of 2,000 environments did in environments-page.
- Apply when: Planning or reviewing a bound of a read of the backfill of gh-pipeline against the stop at one half of the rate limit in the local mode, or a claim that a backfill above the half never ends

## In internal/pipeline, one environment and one set of matrix values is an Environment, and row is the word of the page
- Type: convention
- Recorded: 2026-11-29
- Observed: see-the-live-commit-for-each-matrix-value-rows-of-matrix-values
- Learning: Three audit rounds and a design check of rows-of-matrix-values moved the names around pipeline.Environment: a method RowName and a flag succeededOutsideTheRow brought the page word row into internal/pipeline and were renamed NameWithMatrixValues and succeededElsewhere. The type keeps the word Environment, which its callers in internal/server and internal/poll read as the live deployment of an environment; row stays in internal/server (environmentRow), the docs and the names of tests.
- Apply when: Naming a type, a method, a field or a local of internal/pipeline that is about the rows of the environments page, the matrix values of an environment or the live deployment of a row

## actionlint gives a caller job WorkflowCall only when it names no key of a steps job, environment included
- Type: constraint
- Recorded: 2026-11-29
- Observed: task 1 — see-the-waits-and-the-environments-of-a-commit-in-the-terminal-environments-of-deploy-jobs
- Learning: actionlint v1.7.12 sets Job.WorkflowCall only when a job with uses has none of runs-on, environment and the other keys of a steps job; a caller job that writes environment gets Environment and no WorkflowCall, and GitHub refuses that file. In environments-of-deploy-jobs, a WorkflowCall == nil check beside the environment of a job was dead code, and a test with environment on a caller job failed for that reason.
- Apply when: Reading the environment, the with or the uses of a job in internal/workflow of gh-pipeline, such as the environment that a caller job sends to its reusable workflow, or a check that tells a caller job from a steps job

## The audit raises the sequential reads of Client.WorkflowFiles as a medium runtime finding that earns a round
- Type: recurring-finding
- Recorded: 2026-11-29
- Observed: task 3 — see-the-waits-and-the-environments-of-a-commit-in-the-terminal-environments-of-deploy-jobs
- Learning: Client.WorkflowFiles reads each distinct path with one contents request after the other, and the performance lens of the audit of environments-of-deploy-jobs measured one round trip for each path and raised it as medium runtime, which alone earns a second round. The run declined it, because Client.Runs already reads the jobs of each run in sequence and the keeper and the backfill of the board share and pace that method; a plan that adds reads there must state the sequential cost and that decision in the breakdown or the brief.
- Apply when: Planning or building a change of gh-pipeline that adds paths or reads to Client.WorkflowFiles or another one-at-a-time read of github.Client, such as the reusable workflows of environments-of-reusable-workflows, a read for each run of the CLI, or a refresh of --watch

## Draw a view in place on the alternate screen with auto-wrap off and each line erased before it
- Type: pattern
- Recorded: 2026-11-29
- Observed: task 3 — watch-a-commit-until-its-pipeline-ends-refreshes-of-the-pipeline
- Learning: terminalOutput of internal/cli/watch writes ESC[?1049h ESC[?7l at the start, ESC[H, then ESC[2K before each line and ESC[J after the last one at each refresh, and ESC[?7h ESC[?1049l at the end. ESC[K after a line erased the last character of a line as wide as the screen, and with auto-wrap on a line wider than the screen left characters of the refresh before on its second row; each was a medium runtime finding that earned an audit round.
- Apply when: Drawing a view of gh-pipeline again in place in a terminal, such as a change of the output of gh pipeline --watch in a terminal or a new live view of the CLI

## A test of gh pipeline --watch reaches the path after a refresh with a writer that interrupts at its first write
- Type: pattern
- Recorded: 2026-11-29
- Observed: task 4 — watch-a-commit-until-its-pipeline-ends-refreshes-of-the-pipeline
- Learning: The tests of internal/cli cannot move a fake clock, so a test through cli.Run of the path after a refresh, such as a refresh that cannot reach GitHub, gives cli.Run a context with a guard timeout and a standard error writer that cancels that context at its first write: the watch writes the line, sees the interrupt in its wait, and ends at once. The audit raised the missing test of where that line goes, because the build had accepted the path as one that a cli test cannot reach without a wait of 15 seconds.
- Apply when: Writing a test of internal/cli for gh pipeline --watch that needs the output of a refresh that cannot reach GitHub, or any path of the watch after its first read

## internal/cli decides whether the output is a terminal and gives the decision to the package below it
- Type: convention
- Recorded: 2026-11-29
- Observed: task 3 — watch-a-commit-until-its-pipeline-ends-refreshes-of-the-pipeline
- Learning: newWatch in internal/cli/root.go reads GH_FORCE_TTY and term.IsTerminal of the standard output and calls watch.InTerminal or watch.OutsideTerminal; the audit raised a watch.New that read the process environment itself, because a hidden global then decided a dependency of the type, and its tests had to set GH_FORCE_TTY. Like GH_REPO and the gh token, a process variable is read in internal/cli.
- Apply when: Adding code of gh-pipeline below internal/cli that needs to know whether its output is a terminal, or that reads an environment variable such as GH_FORCE_TTY, NO_COLOR or a GH_PIPELINE_* setting

## The record of one job of a workflow file in internal/workflow is a declaration
- Type: convention
- Recorded: 2026-11-29
- Observed: task 1 — see-the-waits-and-the-environments-of-a-commit-in-the-terminal-environments-of-reusable-workflows
- Learning: pipeline.Job owns the word job and pipeline.YAMLJob owns YAML job, so the private record that workflow.Workflow keeps for each job of the file (its YAML job, environment, uses value, with and name pattern) is declaration; parsedJob and yamlJob each drew a design-check finding in environments-of-reusable-workflows, and the chain of renames cost four design checks.
- Apply when: Naming a type, a field or a method of internal/workflow that holds what a workflow file says about one job, or planning such a type in a design.yaml

## A test that a lookup by key gives nothing holds a value that matches under another key
- Type: pattern
- Recorded: 2026-11-29
- Observed: task 3 — see-the-waits-and-the-environments-of-a-commit-in-the-terminal-environments-of-reusable-workflows
- Learning: The audit raised as medium a case of a test of ReusableWorkflowFiles.GiveEnvironments for a run with no workflow file, because its only file held no job that matched the job of the run, so a lookup that ignored the path still passed. The case that holds passes only when the fixture keeps the matching file under another path.
- Apply when: Writing a test of gh-pipeline that a value keyed by a path, an ID or a name gives nothing when its key is missing, such as a run whose workflow file is not held or a reusable workflow that is not read

## clerk fixup mark commits what is staged, also a git mv of another fix
- Type: constraint
- Recorded: 2026-11-29
- Observed: see-the-waits-and-the-environments-of-a-commit-in-the-terminal-environments-of-reusable-workflows
- Learning: clerk fixup mark stages the files it is given and commits the whole index, so a staged git mv of a file for another task rode into the fixup! commit of task 1, where that file did not exist yet. Stage nothing before clerk fixup mark, and make the rename of a file with its own git commit --fixup=<sha>.
- Apply when: Folding a design-check or audit fix in gh-pipeline that renames a file with git mv, beside fixes of other task commits

## tasks/<story>/decisions.md exists only in the main checkout
- Type: constraint
- Recorded: 2026-11-29
- Observed: watch-a-commit-until-its-pipeline-ends-result-of-the-pipeline
- Learning: .git/info/exclude keeps /tasks/**/decisions.md out of git, so a worktree of a deliverable has no such file, and a run there reads it at facts.repo_root. result-of-the-pipeline did not find it in its worktree and missed entry 8, which asked for a clerk design note of the changed end of output; the note came after the audit, and its design check reopened the audit, with a fold, a mutants run and a suite.
- Apply when: Decomposing or binding a deliverable of gh-pipeline from a worktree, at the step that reads tasks/<story>/decisions.md, or answering a tell of the orchestrator that names an entry of it

## A task that changes what the watch writes also changes the --watch tests of TestRun
- Type: pattern
- Recorded: 2026-11-29
- Observed: task 3 — watch-a-commit-until-its-pipeline-ends-result-of-the-pipeline
- Learning: The --watch tests of TestRun in internal/cli/root_test.go assert the whole output of gh pipeline --watch, so a task that changes what the watch writes, such as a line at its end, turns them red. In result-of-the-pipeline the plan gave root_test.go only to the task of the exit status, and the task of the result line had to carry the new expected output of three tests in its commit.
- Apply when: Decomposing a change of gh-pipeline to what gh pipeline --watch writes, to text.Write, or to another writer whose full output the tests of internal/cli check; put internal/cli/root_test.go in the affected files of that task

## A --watch test of internal/cli can answer a commit with no run that came in one push
- Type: pattern
- Recorded: 2026-11-29
- Observed: task 4 — watch-a-commit-until-its-pipeline-ends-result-of-the-pipeline
- Learning: The watch ends at its first refresh for a commit with no run that came in one push with a newer commit, so a test through cli.Run needs no wait of 15 seconds; serve the answers of the no runs group of TestRun (the compare, the runs of the default branch and the check suite). A plan criterion that no --watch test answers a commit with no run left exit status 0 of a watch with no run unguarded, and the audit raised it as a medium finding.
- Apply when: Planning or writing tests of internal/cli for the end, the output or the exit status of gh pipeline --watch for a commit with no run

## In internal/cli/watch, end, stop and ended name three things
- Type: convention
- Recorded: 2026-11-29
- Observed: task 3 — watch-a-commit-until-its-pipeline-ends-result-of-the-pipeline
- Learning: end names the end of the watch when the pipeline is over (Watch.mustEnd, output.end, which writes the result line); stop names the end at an answer of GitHub or an interrupt (isStoppingAnswer, Watch.stop, output.stop, errStopped); ended names the fact of Pipeline.EndedAt, that every run completed, at the latest end of a run or a job. The audit and a design check of result-of-the-pipeline each raised a name that crossed two of them: pipelineEnded, endedMoreThan, output.ended and output.stopped.
- Apply when: Naming a method, a constant, a test or a docs sentence of gh pipeline --watch about how or when the watch ends, or using Pipeline.EndedAt in the watch

## A field that github.Client maps and the store does not keep makes the poll write each job again
- Type: constraint
- Recorded: 2026-11-29
- Observed: task 1 — see-the-waits-and-the-environments-of-a-commit-in-the-terminal-waits-and-times-to-environments
- Learning: internal/poll skips a write when the value from GitHub equals the value that store.Store holds: jobs through Store.JobAsKept (RepositoryPoller.pollJobs), pull requests with == (repository_poller.go:373). In waits-and-times-to-environments, pipeline.Job.CreatedAt made each poll keep every job again and send an update for each (audit round 1, medium, runtime); the breakdown had said that no poll test changes because the poll fake serves no created_at, and that fake hid the regression.
- Apply when: Adding a field that github.Client maps from GitHub onto pipeline.Job, pipeline.PullRequest or another value that internal/poll compares with what store.Store holds, or planning that no test of internal/poll changes because its fake does not serve the field

## A final rule over all the deploy jobs of a pipeline waits for every run and every job
- Type: recurring-finding
- Recorded: 2026-11-29
- Observed: task 4 — see-the-waits-and-the-environments-of-a-commit-in-the-terminal-waits-and-times-to-environments
- Learning: A rule of pipeline.Pipeline that gives a final answer from all its deploy jobs, such as EndedWithOnlyUnsuccessfulDeployJobs, needs every run at every depth completed and every deploy job ended: a queued or running run can still get jobs that the read did not list, and a completed run can still list a job that has not ended. waits-and-times-to-environments planned only 'every deploy job ended', and audit rounds 2 and 3 each raised a medium runtime finding on one of the two checks.
- Apply when: Planning or building a rule of internal/pipeline over all the jobs or deploy jobs of a pipeline that gives a final answer, such as a result, an end, the environments that it reached, or that it reached none

## A breakdown cannot move new methods of a type to a new file to avoid a merge
- Type: constraint
- Recorded: 2026-11-29
- Observed: task 4 — see-the-waits-and-the-environments-of-a-commit-in-the-terminal-waits-and-times-to-environments
- Learning: clerk finish refuses a method outside the file that declares its type (lint type-methods-split), so a task that puts new methods of Pipeline in a new file to stay apart from another story cannot be built as planned. Put them in the declaring file away from the lines that the other story changes: the methods of Pipeline went after Duration in pipeline.go, and the rebase onto result-of-the-pipeline, which changed State, EndedAt and Duration there, merged with no conflict.
- Apply when: Decomposing a deliverable that adds methods to a type whose file another deliverable or story changes at the same time, such as Pipeline in internal/pipeline/pipeline.go, or writing where a task puts its methods

## A duration of internal/pipeline is named with Time, not Wait or After
- Type: convention
- Recorded: 2026-11-29
- Observed: task 2,4 — see-the-waits-and-the-environments-of-a-commit-in-the-terminal-waits-and-times-to-environments
- Learning: A method or field of internal/pipeline that gives a duration is named with Time: Job.RunTime, Job.WaitTime, ReachedEnvironment.TimeToReach. Job.Wait read as the blocking Wait of sync.WaitGroup, and After is already github.PushChange.After, the SHA after a push; the audit renamed both planned names in waits-and-times-to-environments.
- Apply when: Naming or planning in a design.yaml a method or a field of internal/pipeline that gives a duration or a time of a job, a run, an environment or a pipeline

## A job-line test of internal/cli/text compares linesOfRuns
- Type: convention
- Recorded: 2026-11-29
- Observed: task 5 — see-the-waits-and-the-environments-of-a-commit-in-the-terminal-waits-and-times-to-environments
- Learning: linesUnderCommitLine in text_test.go gives every line after the commit line, also the line Live after and the other runs on the SHA, so a test of the job lines that compares it fails at each change to those later lines; linesOfRuns stops at the first blank line after the runs. The audit raised four job tests that held the line Live after (round 2 of waits-and-times-to-environments).
- Apply when: Writing or changing a TestWrite test of internal/cli/text about the run lines or the job lines, or adding a line that text.Write prints after the runs

## clerk mutants makes no mutant inside a regexp literal
- Type: constraint
- Recorded: 2026-11-29
- Observed: task 2 — us-012-exact-run-links
- Learning: In exact-run-links, clerk mutants made no mutant on the line regexp.MustCompile(`after run (\d+)`) of internal/pipeline/run.go, and the audit found that every test passed with \w+ in place of \d+ (round 1, low). A character class or an anchor of a regexp is guarded only by a test row that puts the excluded character next to the match, such as 'after run 12x', checked with a proposed mutant: clerk mutants --proposals <file> --operators none.
- Apply when: Adding or changing a regexp in gh-pipeline code, such as the text after run of a run name, a pattern of a job name or a wildcard of a workflow file, before clerk finish of the task

## A deliverable that brings a rule to one screen states the gap of the other screen, and the later deliverable names that sentence
- Type: pattern
- Recorded: 2026-11-29
- Observed: task 4 — us-012-exact-run-links
- Learning: exact-run-links linked runs by the run name in gh pipeline only, so 'The Upstream Run' of docs/design.md got the sentence that the store of the board keeps no run name. The plan of board-exact-links named 'The Store' and 'The Board' of docs/design.md but not that section, so the orchestrator added decision 3 of the story to remove it. When a story brings one rule to the CLI and to the board in different deliverables, the docs criteria of the later deliverable name each docs sentence of the earlier one that states the gap.
- Apply when: Decomposing a story of gh-pipeline into deliverables that bring one rule, link or mark to gh pipeline and to the board at different times, such as an exact link, a new state or a new mark, and writing the docs criteria of the later deliverable

## The HTTP client of gh turns control characters of an API answer into caret text
- Type: constraint
- Recorded: 2026-11-30
- Observed: task 1 — us-016-jq-template-filters
- Learning: api.NewHTTPClient of go-gh, which sessionHTTPClient uses, wraps each answer in asciisanitizer with JSON on: each C0 character other than tab, line feed, vertical tab and carriage return, and each C1 character, that the answer writes as a six-byte \u00XX escape reaches the CLI as caret text such as ^[, and DEL stays. The sanitizer reads no other form: the short JSON escapes \b and \f pass as raw backspace and form feed, and encoding/json writes those two characters in that short form, so document.Filter changes \b and \f to \u0008 and \u000c before the sanitizer (unicodeEscapes in internal/cli/document/filter.go). The content of a workflow file comes as base64 and is not sanitized, so a YAML key or an environment name can still hold a raw control character.
- Apply when: Writing a test of internal/cli, a criterion or a docs sentence about control characters in a name, a subject or other text that gh pipeline reads from the GitHub API, sanitizing JSON text with go-gh asciisanitizer, or a guard of gh-pipeline against control sequences in a terminal

## A view that lists the runs of a pipeline at every depth reads them from pipeline.Pipeline
- Type: convention
- Recorded: 2026-11-29
- Observed: task 2 — us-004-json-document
- Learning: Pipeline.RunsAtEveryDepth and Pipeline.OtherRunsAtEveryDepth give the runs of the commit and the other runs on the SHA at every depth of their tree, in creation order, from one walk and sort; the upstream run of a run in such a list is the run whose Downstream holds it. The plan of json-document kept internal/pipeline unchanged and walked the tree in internal/cli/document, and the design lens raised the second copy of the order rule.
- Apply when: Planning or building a view, an output or a page of gh-pipeline that lists the runs of a pipeline flat, at every depth, such as the JSON document, a table of runs or a filter, above all a plan that keeps internal/pipeline unchanged

## A criterion of a writer names the bytes that the reader gets, not the count of Write calls
- Type: recurring-finding
- Recorded: 2026-11-29
- Observed: task 2 — us-004-json-document
- Learning: The plan of json-document had the criterion that document.Write writes the document and a newline with one call, and its test counted the calls of a recording writer; the tests lens raised it as a coupled test, because no caller of the writer sees the count, and the fix compared the bytes in a buffer. text.Write also writes with one call, but no test or contract of gh-pipeline holds that.
- Apply when: Decomposing or testing a writer of gh-pipeline, such as text.Write, document.Write or an output of the watch, above all a criterion or a test that says how many writes the writer makes

## A field that the store keeps for a run needs a value in the run fixtures of each writer of runs
- Type: pattern
- Recorded: 2026-11-29
- Observed: task 1 — us-012-board-exact-links
- Learning: In board-exact-links the store kept the run name, and the breakdown named only the worker (recordedCI in worker_test.go) and the poll (recordedCI in repository_poller_test.go) as paths to test; no backfill test gave a run a run name, so no test failed when the backfill lost it, although the board gets most of its runs from the backfill. The run fixtures of the backfill tests are ciRunAt and deployRunAt in internal/server/backfiller_test.go, and the fakes serve a run through runJSON in setup_test.go and fake_github_test.go.
- Apply when: Decomposing or building a task of gh-pipeline that adds a column of the table runs or jobs, or another field that store.Store keeps from what github.Client gives, such as the run name, a creation time or an environment; write a criterion for the backfill, the worker and the poll, and put backfiller_test.go in the affected files

## A test of a rule that reads the run name needs a fixture whose run name names no run
- Type: recurring-finding
- Recorded: 2026-11-29
- Observed: task 2 — us-012-board-exact-links
- Learning: GitHub gives every run a run name (display_title; the workflow name or the commit subject when the workflow has no run-name), but the run fixtures of internal/layout and internal/server have none. In board-exact-links the tests of the dashed line used only empty run names, so a change that keyed the dash on an empty run name passed every test, and audit round 1 raised it as medium; rows with the run name Deploy and with 'Deploy after run 99' (no run 99 on the commit) killed it.
- Apply when: Writing or reviewing a rule or a test of gh-pipeline that branches on pipeline.Run.RunName or on the rule NamedInRunName, such as the line of the graph, the mark exact or derived, or the JSON word of a link

## The short name of a time zone on the board comes from the language of the browser
- Type: constraint
- Recorded: 2026-11-29
- Observed: task 1 — us-011-viewer-time-zone
- Learning: board.js writes each time of the board with Intl.DateTimeFormat and timeZoneName short, which gives the name of the zone in the language of the browser: Australia/Sydney gives AEDT and AEST in en-AU, but GMT+11 and GMT+10 in en-US, and America/New_York gives EST and EDT in en-US (headless Chrome, viewer-time-zone). So a criterion, a test or a docs example that expects AEDT holds only for a browser language that has that name.
- Apply when: Planning or checking a criterion, a browser check or a docs sentence of gh-pipeline that names the text of a time of the board in a time zone, such as the start of the axis of the timeline (commit-timeline), or that sets a time zone or a language in headless Chrome

## The test of a request in progress at the stop of the server can time out on a busy machine
- Type: constraint
- Recorded: 2026-11-29
- Observed: us-011-viewer-time-zone
- Learning: TestServer/run/a request in progress when the context ends gets its answer before Run returns waits with within, 5 seconds of the real clock. In viewer-time-zone it failed once in task test:unit with 'no result within 5 seconds' at a load average of 10, after a rebase that brought no Go code, and it passed five times alone and in the next run of the suite. Run it alone before you look for a cause in the change, and record the receipt of a suite run that passes.
- Apply when: task test:unit of gh-pipeline fails only in TestServer/run with 'no result within 5 seconds', above all while other runs or a build use the machine, or after a rebase that changed no file of internal/server

## A rule about the lines from a start point of the graph must name the workflow_run run with no upstream run
- Type: recurring-finding
- Recorded: 2026-11-29
- Observed: task 3 — us-010-link-labels
- Learning: layout.placeBand draws a line from the start point of the commit to each run of the first column, and that column also holds each workflow_run run whose upstream run the board did not find. The breakdown of link-labels said that every line from a start point shows recorded, so the board labelled a link that it guessed as one that GitHub records; audit round 1 raised it as medium runtime, and the fix gives every line to a run a RunLink (Upstream nil from a start point) and the label upstream run not found.
- Apply when: Decomposing or building a feature of gh-pipeline that labels, links, colours or explains the lines from a start point or the runs of the first column of the graph, such as the details of a run of details-panel

## Place a text on a line between runs in the gap between the columns, not at the middle of the line
- Type: pattern
- Recorded: 2026-11-29
- Observed: task 2 — us-010-link-labels
- Learning: A column of runs is as wide as its widest box, and a line starts at the right side of its own box, so the middle of a line from a narrower run can stand over a wider box of the same column. layout.newLine puts each label at the middle of the gap to the left of the box that the line goes to (LabelX = ToX - gap/2, on the line), which is the middle of the line from a start point or from the widest run, and graph_test.go has a fixture of a narrow run whose downstream run stands low beside a wider run.
- Apply when: Planning or placing a text, an icon or a mark on a line of the graph in internal/layout, such as a label, a time or a part of the details of a run

## Each text that the graph puts in a gap needs a width test against that gap
- Type: recurring-finding
- Recorded: 2026-11-29
- Observed: task 3 — us-010-link-labels
- Learning: The breakdown of link-labels sized the gap of runs (110 px) for the longest planned label, earlier attempt, and an audit fix later put upstream run not found (22 characters) in the same gap; audit round 2 raised it as medium runtime. The tests size a label at 7 px for each character of the 11px text (labelPlace in graph_test.go), and the switch-on tests of commits_view_test.go check each line of a label against the length of earlier attempt, so a new text goes into those checks or gets two lines.
- Apply when: Adding or changing a label, a mark or another text that internal/server draws on a line or in a gap of the graph, above all a fix late in an implement run

## Plan the values that a page control holds, and its rules, as one type of internal/server
- Type: pattern
- Recorded: 2026-11-29
- Observed: task 1 — us-010-details-panel
- Learning: The plan of branch-selector gave the page of a repository the default branch and the other branches as two loose values, and three methods of commitsView worked out from them which branch the page shows, which branch the address names and the entries of the selector. The audit and three design checks raised the loose pair four times, until the type selectorBranches (isDefault, shownBranchOf, queryOf, names) held the values and answered each question once; each raise cost a reviewer, a fold and a suite run. A selection that a path value of the address names is the same case: details-panel planned no type for the run ID or the job ID of the path, and the design check of the type selection that the build added found the follow path and the link of a box built two ways, until selection gave both from one belowCommit.
- Apply when: Decomposing or designing a page of internal/server with a control that a query or a path value of the address sets, such as a branch selector, a filter, a range of time or the selected run or job of the details; name in design.yaml the type that holds the values of the control and answers its questions, such as which value the page shows and what the address of each value is
## A keep that starts to write for an input that it ignored makes the tests that say it changes nothing false in internal/server and internal/poll
- Type: recurring-finding
- Recorded: 2026-11-29
- Observed: task 2 — us-018-new-run-branches
- Learning: new-run-branches made KeepRun keep the branch of a run of a commit that the store does not hold. The run renamed the worker test that said such a delivery changes nothing, but the poll test at repository_poller_test.go:135 kept its name and stayed green only because its push run had no head_branch, which GitHub always gives (audit round 1, low, naming). The poll fakes build a RunOfCommit with ofRetry or a literal, so a new field is empty in every older fixture.
- Apply when: Changing a keep of internal/server (KeepRun, KeepPush, KeepPullRequest, KeepDeployment) so that it writes for a case that it returned early for, such as a commit, a branch or a repository that the store does not hold; before the commit, search the t.Run names of worker_test.go and repository_poller_test.go for 'changes nothing', 'keeps nothing' and 'keeps no' for that case, and give their fixtures the value that GitHub gives

## A rebase onto main during the build makes clerk finish judge the code against the start commit of the run
- Type: constraint
- Recorded: 2026-11-29
- Observed: task 3 — us-011-commit-timeline
- Learning: After the orchestrator asked commit-timeline to rebase onto main between tasks, clerk finish still compared the design and the exported names with the start commit of the run (8dba883), while clerk step gave the new merge base. It refused task 3 for the types Branch, selectorEntry and selectorBranches, and task 6 for the fields Address and Shown, which branch-selector had landed on main. Each refusal needs clerk design note <name> with the reason that the name came from main at the rebase, and each note gets a design check that costs about 100k tokens of an agent, so give one reviewer the prompts of all such notes.
- Apply when: An orchestrator asks an implement run of gh-pipeline to rebase onto main before its last task, or main moves under a run during the build and the run rebases to take a store version or a shared file; expect clerk finish to refuse the names that main added

## A rule that places one item for each step of a time span needs a bound on the count of items
- Type: constraint
- Recorded: 2026-11-29
- Observed: task 1 — us-011-commit-timeline
- Learning: The plan of commit-timeline gave the ticks of the timeline a step of 120 minutes for any axis longer than 20 hours, with no bound, so a manual run days after the push gave hundreds of ticks. The server tests keep runs with no creation time (runOf in commits_view_test.go), so an in-progress pipeline there spans from year 1 to now, Pipeline.Duration saturates time.Duration, and a loop that added the step to a time until the end overflowed and hung TestCommitsView for 10 minutes. The orchestrator chose a step that is the smallest whole multiple of 120 minutes with at most 10 ticks, and the loop counts the ticks from length/step.
- Apply when: Decomposing or building code of gh-pipeline that places one tick, column, row or other item for each step of a time span of a pipeline, a run or a deployment, such as the axis of the timeline; write the bound on the count as a criterion, loop over a count rather than add a step to a time, and test a span that saturates time.Duration

## In internal/server, a box of jobs is a job box, and job names one job
- Type: convention
- Recorded: 2026-11-29
- Observed: task 3 — us-010-details-panel
- Learning: The audit of details-panel raised jobDetails, the details of a box of jobs that holds one jobRow for each job, as one word for two concepts: layout.JobBox, shownJobBox and selectsBoxOf already say job box, and a reader of selected.Job.State expected the state of one job. The code now says jobBoxDetails, newJobBoxDetails and selectedCommit.JobBox.
- Apply when: Naming a type, a field, a method or a docs word of internal/server or internal/layout about a box of jobs of the graph and its details, or planning one in a design.yaml

## A planned file of template data whose type groups never refer to each other is two files
- Type: recurring-finding
- Recorded: 2026-11-29
- Observed: task 1 — us-010-details-panel
- Learning: The plan of details-panel put the details of a run (runDetails, shownUpstream) and of a box of jobs (jobBoxDetails, jobRow) in one new file internal/server/details.go. The two groups never refer to each other, so the audit raised the file under architecture-principles §7, and the fix split it into run_details.go and job_details.go across four task commits with a filter-branch rewrite. Plan one file for each group of types that refer to each other, named for its main type.
- Apply when: Decomposing a story of gh-pipeline that adds template data types to internal/server, such as the details of two kinds of selection, and writing the affected files of its tasks or its design.yaml

## Tell the commit agent of an implement run to write no line about the task list
- Type: pattern
- Recorded: 2026-11-29
- Observed: task 3 — us-010-details-panel
- Learning: clerk finish stages tasks.json and tasks.md with the code of each task, and the commit agent of details-panel task 3 ended its message with 'The task list marks this task as done.'; it took a filter-branch --msg-filter before the land to remove it. The prompts that said 'Do not write a line about the task list in the message' gave clean messages for tasks 4 and 5.
- Apply when: Writing the prompt for the commit agent or the pcommit skill after clerk finish in an implement run of gh-pipeline

## A rebase during a run leaves clerk at the old base
- Type: constraint
- Recorded: 2026-11-29
- Observed: us-018-branch-pushes
- Learning: clerk keeps the start commit of a run in its run record, and no command moves it. After branch-backfills rebased onto a main that two other deliverables had moved, clerk finish listed 13 of their types and fields as unplanned design changes of the run, and each note asked for a design check; clerk fixup, clerk audit run, clerk mutants and clerk design show also default to the old base, so each call needs --base <the new base>, and the range from the old base holds the commits of the other deliverables. A rebase by hand after the audit, before clerk land, is worse: branch-pushes rebased onto main in its worktree, and clerk then read the acceptance of the audit and the match of the request as stale, and clerk audit accept asked for a mutants run over the files that main brought in (74 mutants of another deliverable, two of them live). The permission mode refused git reset --hard to undo the rebase. clerk land --integrate rebases itself and then asks only for a new suite receipt.
- Apply when: Rebasing the branch of an implement run of gh-pipeline onto main before its land, for example after the orchestrator says that another deliverable landed and asks the run to fix the conflicts, or reading findings of clerk finish that name types that the run did not write; after the audit, leave the rebase to clerk land --integrate
## A read of GitHub that a page starts needs a stop at a share of the rate limit, also with a GitHub App
- Type: recurring-finding
- Recorded: 2026-11-29
- Observed: task 2 — us-018-branch-backfills
- Learning: Only the local mode holds every read at a share of the rate limit; with a GitHub App the board reads until GitHub refuses. The backfill of a branch, which the first page of a branch starts and which costs about 452 calls, could spend the hour of an installation in one pass and starve the worker (audit round 1, medium). Before the reads of each item, read the rate limit (GitHub counts no call for GET /rate_limit) and stop with github.RateLimit.Refusal at a named unused share; a GitHub Enterprise Server with no rate limit answers 404.
- Apply when: Planning or building a read of GitHub in gh-pipeline that a viewer, a page or a delivery can start, such as the backfill of a branch, a read on demand or a retry, above all one that costs more than a few calls; write the stop at a share of the rate limit as a criterion

## A keep of rows under a parent row must check the parent in the write lock, because a rejoin of the repository does not make the parent again
- Type: recurring-finding
- Recorded: 2026-11-29
- Observed: task 1 — us-018-branch-backfills
- Learning: branch_commits hangs off a row of branches. When a repository leaves the store and joins it again during the backfill of a branch, the repository comes back but the row of the branch does not, and a later keep failed on the foreign key with an error that did not say that the repository left, so the backfill logged that it starts again within an hour and never did (audit rounds 1 and 2, medium). Each keep of such rows checks the parent row inside writeLocked and wraps store.ErrLeftTheStore, and the caller logs that the backfill ended.
- Apply when: Adding a keep, a mark or a log line of gh-pipeline for rows that hang off a row that a backfill, a page or a delivery creates, such as the branches and branch_commits that branch-pushes keeps after a push, or a log line that promises a retry

## boardAfterSetupWith gives the App a private key that does not parse
- Type: pattern
- Recorded: 2026-11-29
- Observed: task 3 — us-018-branch-backfills
- Learning: The test helper boardAfterSetupWith writes credentials whose private key does not parse, so each installation token fails and each backfill stops with that error. A test of internal/server that signs a viewer in and also reads GitHub through the App, such as a page that starts the backfill of a branch and waits for its update, uses backfillingBoard, which writes a key that parses, with a fake that answers the sign-in and the installations of the viewer.
- Apply when: Writing a test of internal/server that signs a viewer in and also needs a read of GitHub with an installation token, such as an end-to-end test of a page and a backfill

## require.Equal fails between a named slice type and its plain slice
- Type: constraint
- Recorded: 2026-11-29
- Observed: task 2 — us-011-reached-environments
- Learning: testify compares types as well as values, so a store or client method that changes its return type from []pipeline.Deployment to the named pipeline.Deployments fails every test that compares its result with a []pipeline.Deployment literal: in reached-environments the audit called that change small, and it failed 31 tests in internal/store and internal/poll. A plain slice is assignable to a parameter of the named type, so a caller gets the methods of the named type with := and no conversion.
- Apply when: Planning or fixing a change of the return type of a method of store.Store, github.Client or another reader of gh-pipeline to a named collection type, such as pipeline.Deployments or github.WorkflowFiles, or judging an audit finding that asks for it

## In gh-pipeline, live is the live commit of an environment now, and reached is what a deploy job did
- Type: convention
- Recorded: 2026-11-29
- Observed: task 3 — us-011-reached-environments
- Learning: Environment.Live, shownPipeline.LiveChip, liveIn and the Live chip of a row name the commit that an environment runs now; an environment that a deploy job deployed to with success, also after a later deployment replaced it, is reached: Job.Reached, Pipeline.ReachedEnvironments, shownReachedEnvironment and the ReachedChip of a job bar. The plan of reached-environments named the chip of a bar LiveChip, and its design check raised one word for two concepts in one package. The text on the page can still say live, as the story does.
- Apply when: Naming a type, a field, a method, a test helper or a docs word of internal/pipeline or internal/server about the environments that a commit, a job or a deployment reached or runs now, or planning one in a design.yaml

## New data on the jobs of the selected commit reaches the header, the graph, the timeline and the details
- Type: recurring-finding
- Recorded: 2026-11-29
- Observed: task 2 — us-011-reached-environments
- Learning: selectedCommitOf builds one pipeline, and the header, the graph, the timeline and the details of a run or a box of jobs all read its jobs. reached-environments gave the jobs their environments from deployments for the header and the timeline, and the details table of a box of jobs changed with them: docs/server.md still said that a job of a reusable workflow shows no environment there, and no task named the docs sentence or a test. The run found it only after task 3.
- Apply when: Decomposing a story of gh-pipeline that gives the jobs or the runs of the selected commit new data in selectedCommitOf, such as an environment, a matrix value, a time or a link; name each page part that reads them, with its docs sentence and a test, in the affected files

## A keep that skips an item because its backfill reads it must give the mark a new time first, with one write that says whether it marked
- Type: recurring-finding
- Recorded: 2026-11-29
- Observed: task 3 — us-018-branch-pushes
- Learning: The plan of branch-pushes made a push to a branch that waits for its backfill keep nothing, because the backfill reads the newest commits. The audit (rounds 2 and 3, medium runtime) showed that with webhooks a push that comes after the backfill read the head and before MarkBranchBackfilled is lost for good, because the next push compares from its own Before. The fix gives the mark a new time with one conditional UPDATE before the check (Store.MarkWaitingBranchToBackfill says whether it marked a row), so MarkBranchBackfilled keeps the branch waiting and the backfiller backfills it again. A check first and a mark after lost the same push when the backfill committed between them, and a signal of the backfiller for a row that the write did not mark started each failed backfill again at each push to any branch.
- Apply when: Planning or building a keep of gh-pipeline that skips an item because a backfill that waits or runs reads it, such as a push, a run or a pull request of a branch or of a repository that waits for its backfill, or a boundary of a breakdown that says such an item keeps nothing

## A poll read that a second keep starts to use asks once with no SHA before when that keep starts
- Type: pattern
- Recorded: 2026-11-29
- Observed: task 4 — us-018-branch-pushes
- Learning: The read of the newest commit of a branch serves both the commits behind of live deployments and the keep of a branch push, with one SHA before in answersBefore.branchSHAs. A branch that the poll read as the branch of a live deployment while it waited for its backfill got a 304 at the first pass after the backfill, so the push that came during the backfill stayed out (audit round 1, medium runtime, reproduced with the real board). answersBefore.readForPushes now records each branch that a pass read for pushes; a branch that is not in it asks with no SHA before, and forgetReadsForPushesExcept drops a branch that leaves the set, after a new mark or past the bound of 50.
- Apply when: Adding a keep to a conditional read of the poll of gh-pipeline that another keep already uses, or changing which items a pass reads for a keep, such as the branches of live deployments and the backfilled branches, or the ETag of a list that two keeps share

## A JSON output of gh pipeline writes through document.Filter, so --jq and --template apply
- Type: convention
- Recorded: 2026-11-30
- Observed: task 3 — us-016-jq-template-filters
- Learning: printPipeline makes one document.Filter from --jq or --template before it reads GitHub, and both JSON outputs write through it: Filter.Write for --json and watch.AsJSON for --watch --json; document.Filter{} writes the whole document. A new JSON output that calls document.Write prints the whole document and ignores the filter of the person, with no error.
- Apply when: Adding or changing an output of internal/cli that prints the JSON document, such as a document for a pull request, a new mode of --watch --json, or a new command with --json

## A layer that passes a value through needs one test of the pass, not one for each kind of the value
- Type: recurring-finding
- Recorded: 2026-11-30
- Observed: task 2 — us-016-jq-template-filters
- Learning: The breakdown of jq-template-filters gave the watch a criterion for a jq filter, one for a template filter, and one for a filter at each kind of stop; jsonOutput only passes the filter to Filter.Write at its end, and the tests lens raised the template test and the two stop tests as repeats of tests that already ran the same path, so they were deleted. The kinds of the value are tested in the package that branches on them (TestFilter), and an end-to-end case in TestRun covers the two together.
- Apply when: Decomposing or testing a task of gh-pipeline that passes a new value, such as a filter, an option or a writer, through internal/cli/watch or another layer that does not branch on it

## A host from a pasted URL gets GH_ENTERPRISE_TOKEN unless the CLI checks auth.KnownHosts first
- Type: constraint
- Recorded: 2026-11-30
- Observed: task 4 — us-015-pull-request-selection
- Learning: go-gh's auth.TokenForHost gives GH_ENTERPRISE_TOKEN or GITHUB_ENTERPRISE_TOKEN to every host that is not github.com, also a host that gh does not know, so sessionHTTPClient sends that token to any host that a pasted URL names, also a host behind github.com@ userinfo. The breakdown of pull-request-selection called the URL task blast radius low because 'the session client sends each host only the token that gh holds for that host'; the audit upheld a high finding, and the fix refuses a URL host that is not in auth.KnownHosts (normalized) before any request. go-github also puts the owner and the name into repos/%v/%v with no escape, so an owner or a name from a decoded URL path must be limited to [A-Za-z0-9-] and [A-Za-z0-9_.-] and must not be . or .., or an encoded ? or # reaches the API query.
- Apply when: Planning or building a command of gh-pipeline that takes a host, an owner or a repository name from text that a person pastes, such as the URL of a pull request, a run or a commit, and reads GitHub with sessionHTTPClient or github.Client

## A --watch test through cli.Run sees one refresh, so it cannot hold a rule about later refreshes
- Type: recurring-finding
- Recorded: 2026-11-30
- Observed: task 3 — us-015-pull-request-selection
- Learning: The watch of internal/cli waits 15 seconds of real time between refreshes, and a commit whose runs ended ends it at the first refresh, so a test through cli.Run proves only what happens before and in the first refresh. In pull-request-selection the audit raised the test of '--pr --watch keeps the commit that it selected at its start' as a medium finding in two rounds, once for its claim and once for the renamed claim; the fix named the test for one read and the first refresh, and the rule stays guarded only by the code that builds the read function on the commit selected before the watch.
- Apply when: Writing a criterion or a test name of internal/cli about --watch that speaks of a later refresh, such as a watch that keeps its commit, its pull request or its repository, or a read that happens once for the whole watch; plan that test in internal/cli/watch with synctest, or name the cli test for the first refresh

## A commit message line that starts with # is lost
- Type: constraint
- Recorded: 2026-11-30
- Observed: us-015-pull-request-selection
- Learning: git commit strips each message line that starts with # as a comment, and the commit agent wraps its prose with no check, so in pull-request-selection the lines that began with #54 and #issuecomment-1 vanished from two task commits and took half a sentence with them; the run wrote both messages again. A message about a pull request number, an issue number or a URL fragment keeps the # inside a line, for example 'the value #54', and the run reads git log -1 --format=%B after the commit.
- Apply when: Committing a task of gh-pipeline whose message names a pull request or issue number such as #54, or a URL fragment such as #issuecomment-1, through the commit or pcommit agent

## A new test of an earlier task's code goes into that task's commit with the output of that commit
- Type: pattern
- Recorded: 2026-11-30
- Observed: task 4 — us-020-job-stages
- Learning: In us-020-job-stages an audit test of the stable sort of task 3 expected the after parts of task 4, so it was folded onto task 4, and run-verifier raised that the task 3 commit left its sort with no test. The fix put the test with the output of task 3 (no after) in the task 3 commit, and task 4 changed one expected line. A git rebase -i that adds a test block to an earlier commit can replay the later commit with no conflict and keep both copies of the block, so compare git diff <old tip> HEAD after it. In GIT_SEQUENCE_EDITOR use perl -pi -e, because git runs /usr/bin/sed, which reads -i as BSD sed does.
- Apply when: Folding an audit fix that adds a test of an earlier task's code when a later task commit changes the output that the test expects, such as a TestWrite job line of internal/cli/text

## slices.SortFunc keeps the order of equal items up to 12 items, so a test of a stable sort needs 13
- Type: constraint
- Recorded: 2026-11-30
- Observed: task 3 — us-020-job-stages
- Learning: slices.SortFunc in the Go version of gh-pipeline sorts 12 or fewer items with an insertion sort, which keeps equal items in order, so a test of 12 or fewer items passes when SortStableFunc becomes SortFunc; the audit of us-020-job-stages raised this at medium. One item of a later stage first and then 12 items of one stage makes SortFunc move the seventh item to the front, as the TestWrite scenario 'a run of more than 12 job groups keeps the order of the first jobs in each stage' shows. Prove such a test with a proposed mutant that changes SortStableFunc to SortFunc.
- Apply when: Writing or testing code of gh-pipeline that calls slices.SortStableFunc, sort.SliceStable or sort.Stable, where the order of equal items is a behaviour that a caller sees

## Write the examples of the text output in the docs from the output of text.Write
- Type: pattern
- Recorded: 2026-11-30
- Observed: task 5 — us-020-job-stages
- Learning: A job line of docs/cli.md and README.md lines up as many as six columns of its run (stage number, name, run time, wait, environment, after) by display width. In us-020-job-stages a temporary test in internal/cli/text that called text.Write with the run times, waits, environments and needs of each example gave every job line of eight examples, while a count by hand in a TestWrite scenario of the same columns was one space short. Delete the temporary test with /bin/rm -f before clerk finish, because rm asks for a confirmation in this shell.
- Apply when: Changing what text.Write writes on a job line or a run line, together with the examples of the text output in docs/cli.md and README.md

## A decision over the fields of one pipeline value is a method of that value, and each writer keeps only its words
- Type: recurring-finding
- Recorded: 2026-11-30
- Observed: task 1,2 — us-015-pull-request-output
- Learning: The planned design of pull-request-output let internal/pipeline keep only the facts of GitHub (Closed, Merged) and let text and document each decide open, merged or closed; the design check of the first task and the audit both raised the copied rule, and the fix was SelectedPullRequest.Phase() with the enum pipeline.PullRequestPhase, which text maps to its marks and document maps with stateWords, as ruleWords maps pipeline.Rule. A plan that names words per writer must still put the decision on the type that holds its inputs.
- Apply when: Planning or building a value of internal/pipeline that both internal/cli/text and internal/cli/document show, or the board too, where each output branches on a combination of its fields, such as the state of a pull request, a deployment or a run

## In gh-pipeline, PullRequest is the pull request of the board, and the pull request of --pr or a URL is SelectedPullRequest
- Type: convention
- Recorded: 2026-11-30
- Observed: task 1,3 — us-015-pull-request-output
- Learning: pipeline.PullRequest and github.Client.PullRequest are the pull request of the board (no head commit after a close), and pipeline.SelectedPullRequest and Client.SelectedPullRequest are the one that --pr or a URL selects; the planned field Pipeline.PullRequest and the function readPullRequest were both renamed (Pipeline.SelectedPullRequest, readSelectedPullRequest) after a design check and an audit raised the clash. The JSON key pullRequest stays, because the document has no other pull request. In internal/pipeline, State is the state of a run, a job, a deployment or a pipeline, so the open, merged or closed decision of a pull request is PullRequestPhase, not a State() method.
- Apply when: Naming a field, a function, a type or a method of gh-pipeline for a pull request, or for the state of one, in a planned design or in code, above all in internal/pipeline and internal/cli

## GitHub gives a null merge_commit_sha for an old merge, so SelectedPullRequest shows it as closed with no merge
- Type: constraint
- Recorded: 2026-11-30
- Observed: task 1 — us-015-pull-request-output
- Learning: Client.SelectedPullRequest sets MergeCommitSHA only from merge_commit_sha, which GitHub gives as null for some old merges (the client test of the board uses a merge of 2012), and Merged() reads MergeCommitSHA, so such a pull request has the phase closed with no merge, the mark closed and the pipeline of its last head commit. Its commit has no run of GitHub Actions, so the run of pull-request-output left it, and the audit named it its largest open question.
- Apply when: Planning or auditing a view of gh-pipeline that labels a pull request merged or closed, or that reads Merged() of pipeline.PullRequest or pipeline.SelectedPullRequest as the merged flag of GitHub

## A rule of a job group says whether a skipped job counts as started
- Type: recurring-finding
- Recorded: 2026-11-30
- Observed: task 2 — us-020-job-group-lines
- Learning: A skipped job has the status completed, so JobGroup.State counts it as started (icon ●) while JobGroup.RunTime leaves it out. The plan of job-group-lines said 'the status of its first job when no job of it started'; audit round 1 found 'completed' beside ● for a group with a skipped first job, and round 2 found the same two meanings of 'started' in docs/cli.md. JobGroup.Status gives the status of the first job that was not skipped.
- Apply when: Planning, building or documenting a rule of gh-pipeline over the jobs of a JobGroup, a run or a box of the graph that depends on whether a job started, such as a state, an icon, a run time, a status in place of a run time, or a docs sentence about them; write in each criterion whether a skipped job counts as started

## In internal/cli/text, the text of one line in a column is a cell; label and column are taken
- Type: convention
- Recorded: 2026-11-30
- Observed: task 2 — us-020-job-group-lines
- Learning: label is the text on a graph line (layout.Line.LabelX, view shownLine.Label), and column is a column of boxes in internal/layout or a count of character columns in internal/view (jobNameColumns, cut). job-group-lines named the text of the name column of each line labels, then nameColumns, and audit rounds 1 and 2 each raised the name. The code uses nameCells, jobNameCell and groupNameCell, and nameColumnWidth for the width of the column.
- Apply when: Naming a slice, a parameter or a helper of internal/cli/text for the text that one line puts in a column of the job lines, or planning such a name in a design.yaml

## A test that makes every read of a job fail must also fail its token request and GET /rate_limit
- Type: pattern
- Recorded: 2026-12-02
- Observed: task 4 — us-028-failed-reads-note
- Learning: github.Reads counts each answer below 400 and each 404, 409 or 422 as a success, and the fakeGitHub of internal/server answers 404 to each request that it does not know. A backfill that a mark of the worker starts asks for its own installation token, and the poll reads GET /rate_limit after each pass, so in failed-reads-note a 500 on the paths under /repos/ alone showed the note and ended it again in the same pass. Fail each path of the job (gitHubWithServerErrors with /repos/ and /rate_limit, or gitHubThatStops in server_test.go), give the backfill an answer that changes nothing, such as 403, or answer the token request with 403 after the first token.
- Apply when: Writing a test of internal/server that expects the note of failed reads, or a count of failed reads (US-029), while the reads of one job of the board fail, such as the poll, the worker or the backfill, or the read of the rate limit of rate-limit-check

## The worker reads a run from GitHub only when the store does not hold it or the delivery has a newer attempt
- Type: constraint
- Recorded: 2026-12-02
- Observed: task 4 — us-028-failed-reads-note
- Learning: keeper.mustReadFromGitHub reads the jobs and the workflow file of a run only for a run that the store does not hold, or for a run_attempt above the held attempt. A second workflow_run delivery of the same attempt, also with a new status, reads nothing from GitHub, so a test that posts it to make the worker read again sees no read. Post the delivery with run_attempt 2, then 3 (postRunWith with the field run_attempt).
- Apply when: Writing a test of internal/server that needs the worker to read the jobs of a run from GitHub again, such as a failed read of the worker followed by a successful one, or a count of the reads of the worker

## A test that compares two renders of a page must hold no pipeline that counts its time
- Type: recurring-finding
- Recorded: 2026-12-02
- Observed: task 2 — us-028-failed-reads-note
- Learning: The header of the selected commit writes data-seconds and the duration from time.Now() for a pipeline that has not ended, a queued or an in-progress run. A view test on the real clock that rendered a commit page with and without the note and compared the two with require.Equal failed 42 times in 3000 runs, each time a second boundary fell between the renders; the audit raised it as a medium runtime finding. Give each run of the fixture an end, or run the test in synctest so both renders read one time.
- Apply when: Writing a test of internal/view or internal/server that renders a page twice and compares the bodies, such as a page with and without a message, a note or a part, or a page before and after an update

## A page reads the messages of the whole board before its own reads, so a test of what its own read changed checks the next page
- Type: recurring-finding
- Recorded: 2026-12-02
- Observed: task 4 — us-028-failed-reads-note
- Learning: commitsView.show and environmentsView.show compute the note of failed reads and the header of the viewer when the request starts, and read the list of the viewer from GitHub after that. A test that checks the first page after a failed read of the list cannot see what that read did to a message of the whole board; the audit raised such a test as one that cannot fail. Request the page a second time, or open a stream before the read, and check the second page.
- Apply when: Writing a test of internal/server that a read which a page itself makes, such as the list of the repositories of a viewer, does or does not change a message or a note of the whole board

## A new job of internal/server that reads GitHub after a wait also reads in the tests of internal/poll, which run the whole board
- Type: pattern
- Recorded: 2026-12-02
- Observed: task 1 — rate-limit-check
- Learning: The tests of internal/poll run the whole board (pollingBoardWithCommit, localPollingBoardWithCommit), so a job of internal/server that reads GitHub after a wait reads in them too. In rate-limit-check, the read of GET /rate_limit after each minute with no other read broke two tests of repository_poller_test.go that timed the passes by the reads of the rate limit while the poll waited more than a minute, and one test of the note in server_test.go whose idle of 5 minutes now held a successful read; the breakdown named neither file. Time the passes by the first read of each pass (the newest commit), and keep the idle of a test under a minute when it must see the reads of one job only.
- Apply when: Decomposing or building a job of internal/server that reads GitHub on a timer or after an idle, such as the connection check, a repair or a poll; put internal/poll/repository_poller_test.go and the server tests that idle a minute or more or count a request (timesOf, requestsOf, requests()) in the affected files

## A read that fetches no data moves the time of the data in the note of failed reads
- Type: recurring-finding
- Recorded: 2026-12-02
- Observed: task 4 — rate-limit-check
- Learning: github.Reads counts every success, so a read that fetches no data of a repository, such as the GET /rate_limit of connectionChecker, moves LastSuccessAt and the time after 'The data is from' in the note. Audit round 1 of rate-limit-check reproduced a note whose time moved each minute during a refusal of the rate limit while the board read no data (medium, runtime); the fix makes the job make no read until the time of the refusal. Before a new job reads through recordingConfig, decide whether its success may move the time of the data.
- Apply when: Adding a read to a job of internal/server that goes through the transport of github.Reads (recordingConfig) and fetches no data of a repository, such as a check, a ping or a read for the numbers of US-029, or changing what moves LastSuccessAt

## The connection check of the board reads the rate limit of one installation only
- Type: constraint
- Recorded: 2026-12-02
- Observed: task 5 — rate-limit-check
- Learning: connectionChecker reads GET /rate_limit with the client of the first repository of the store by owner and name, and only after a minute with no other read of the board. So with a GitHub App of more than one installation, a used-up limit of another installation shows no note, and a poll that reads one installation every 15 seconds keeps the check from any read. Audit round 2 of rate-limit-check raised docs that promised the note of a refusal for every installation.
- Apply when: Planning or documenting a rule that reads the outcome of the connection check as the state of the whole board, such as the health numbers of US-029, a note for each installation, or a docs sentence about the note of a refusal of the rate limit

## In the zsh of the runs, a redirection onto a file that exists fails with file exists
- Type: constraint
- Recorded: 2026-12-02
- Observed: task 3 — rate-limit-check
- Learning: The shell of the runs sets noclobber, so cat > file <<EOF onto a file that exists prints '(eval):1: file exists: <path>' and leaves the file as it was. In rate-limit-check, a template then named a field that the unchanged Go file did not have, and the view tests failed with 'the part read-problem does not end', which pointed away from the cause. Write a whole file with the Write tool, or use >| in the shell.
- Apply when: Overwriting a file with a shell redirection in a run of gh-pipeline, such as a heredoc to a Go file, a template or a log file that exists

## The board records a refusal of the rate limit at a different share in each mode
- Type: constraint
- Recorded: 2026-12-02
- Observed: task 5 — check-the-health-of-the-board
- Learning: connectionChecker records a refusal when the calls left reach the share that the board leaves unused: none left with webhooks, one fifth in the poll mode, one half in the local mode (the stop of RateLimitStop). The breakdown of operator-addresses named only the local mode and a used-up limit with a GitHub App as the refusals that make /health answer 503, and audit round 1 reproduced a 503 in the poll mode with 900 of 5000 calls left (medium, runtime).
- Apply when: Planning, documenting or testing a rule of gh-pipeline that a refusal of the rate limit changes, such as the health address of US-029, the note of failed reads, or a docs sentence or a criterion that lists when the reads stop; name the share of each of the three modes

## A test that a path of internal/server answers 403 at another host or needs a sign-in extends the path lists of TestServer
- Type: convention
- Recorded: 2026-12-02
- Observed: task 2,3 — check-the-health-of-the-board
- Learning: Server.ServeHTTP refuses a host that is not a loopback host in the local mode, and needsSignIn decides the sign-in, before any route, so a handler test of either rule fails for the reason of the Server test. TestServer holds both rules as path lists: the 403 test of the group host, and the pages of the group sign-in rule. Audit round 1 of operator-addresses raised the 403 tests of TestHealth and TestMetrics as copies of the host test (low, quality).
- Apply when: Writing tests for a new path or handler of internal/server, such as a page, an address for an operator or a stream, that must answer 403 at a host that is not a loopback host in the local mode, or must need or skip the sign-in with a GitHub App

## The path and route constants of internal/server live in server.go beside needsSignIn
- Type: convention
- Recorded: 2026-12-02
- Observed: task 2,3 — check-the-health-of-the-board
- Learning: A handler type of internal/server does not read its own path: only Server reads it, to add the route in each constructor and to free the path in needsSignIn. So a path constant in the file of the handler is a second component of that file, and audit round 1 of operator-addresses raised healthPath and metricsPath in health.go and metrics.go under architecture-principles 7 (low, quality); they moved to the const block of server.go.
- Apply when: Adding a route of internal/server whose path a rule of Server also reads, such as a path with no sign-in, or planning the files of such a handler in a design.yaml

## A text of a job from its status and a part from a record that a later read keeps must agree while the record is missing
- Type: recurring-finding
- Recorded: 2026-12-02
- Observed: task 3,4 — us-023-approval-wait
- Learning: The breakdown of approval-wait gave a job with the status waiting the text 'Waits for approval' from its status alone, but drew its approval part only when the run held its approval record, which the keeper reads later and the backfill never reads. The audit found the page saying 'Waits for approval' beside 'waited 5m 00s for a runner'; the fix lets the status decide both, with Run.ApprovalWaitTimeOf and Run.RunnerWaitTimeOf treating a waiting job as waiting for approval also with no approval.
- Apply when: Decomposing a story of gh-pipeline that shows a state of a job or a run in one page part from a GitHub status and in another part from a record that a separate read keeps, such as approvals, deployments or check runs; write a criterion for the time before the record is read

## A rule of internal/pipeline over a job and a record of its run is a method of Run that takes the job
- Type: convention
- Recorded: 2026-12-02
- Observed: task 4 — us-023-approval-wait
- Learning: The planned design of approval-wait put EndedWithNoApproval, ApprovalWaitTime and RunnerWaitTime on pipeline.Job with an Approval argument, so every caller in internal/layout and internal/view looked the approval up with Run.ApprovalOf and repeated the branch for no approval, and one caller skipped it. The design check moved all three to pipeline.Run (JobEndedWithNoApproval, ApprovalWaitTimeOf, RunnerWaitTimeOf), beside ApprovalOf and JobURL, and the Job methods became unexported.
- Apply when: Planning or naming in a design.yaml a rule of internal/pipeline that needs a job and a record that its run holds, such as the approval of its environment, its deployment or its upstream run

## Fold a design-check fix that moves names across task commits onto the commit of the design change
- Type: pattern
- Recorded: 2026-12-02
- Observed: task 4 — us-023-approval-wait
- Learning: In approval-wait the design check of task 4 asked to move methods that tasks 1 to 3 had added and called. clerk fixup mark --onto <the task 4 commit> put the whole move, its tests and the new callers into that one commit, so the commits of tasks 1 to 3 kept their old names and each commit still built and vetted alone; a fold of each hunk into the commit that first wrote the line would have broken the later commits or conflicted in the replay.
- Apply when: Folding a design-check or audit fix in gh-pipeline that renames, moves or unexports a name that earlier task commits add and call, with clerk fixup mark

## The right column of the timeline has a fixed width, so a new text there needs a look in a browser
- Type: constraint
- Recorded: 2026-12-02
- Observed: task 4 — us-023-approval-wait
- Learning: Each row of the timeline is its own grid with grid-template-columns 260px minmax(0, 1fr) <fixed>, so the right column cannot grow to its text and keep the bars aligned. At 72px it cut 'Waits for approval' and 'cancelled', and only a headless Chrome screenshot showed it; approval-wait widened it to 150px, about 18 characters of the mono font.
- Apply when: Adding or changing a status, a word or a duration that the right column of the timeline of internal/view shows, such as a new state of a job or a run

## sed on this machine is GNU sed, so sed -i '' reads '' as a file
- Type: constraint
- Recorded: 2026-12-02
- Observed: task 4 — us-023-approval-wait
- Learning: The sed on the PATH of the runs is /opt/homebrew/bin/gsed. sed -i '' 's/a/b/' file prints "can't read s/a/b/: No such file or directory" and leaves the file as it was; in approval-wait the screenshot after such an edit still showed the old stylesheet. Use sed -i 's/a/b/' file, or edit with Python or the Edit tool.
- Apply when: Editing a file in place with sed in a run of gh-pipeline, such as a value in board.css, a template or a Go file

## Rebase onto a moved main after the design check of the last task and before the suite step
- Type: pattern
- Recorded: 2026-12-02
- Observed: check-the-health-of-the-board
- Learning: In us-029-rate-limit-metrics, main took 14 Go files of another story during the build. The run rebased after the design check of its last task and before the suite step: no clerk finish was left to refuse the names of main, clerk step took the new merge base as facts.base, clerk audit run --base <new main> reviewed only this run's diff, clerk mutants --base <new main> --since-last-run closed clerk audit accept, and clerk land had nothing to replay. The run passed --base <new main> to clerk audit run, clerk fixup replay and clerk mutants.
- Apply when: The orchestrator or git log says that main moved during the build of an implement run of gh-pipeline, above all with Go files, and the run has not started its audit; do not rebase between tasks, and do not leave the rebase to clerk land

## A page part that shows a count and its list reads both in one store read
- Type: recurring-finding
- Recorded: 2026-12-03
- Observed: task 3 — See the commits that an environment does not have yet
- Learning: In commits-behind-list the environments page took the count of commits behind from Store.Deployments and the list from a second read, Store.NewestCommitsBehind; audit round 1 reproduced a KeepCommitsBehind between the two reads that gave a heading and a compare link from one write and a list from another (medium, runtime). The fix replaced the planned method with Store.CommitsBehind, one SELECT of the deployment LEFT JOIN its rows, which SQLite reads from one snapshot. Plan one store read for the values of a page part that one keep writes in one write.
- Apply when: Planning or building a page part of gh-pipeline that shows values that one keep of store.Store writes together, such as a count and its list, a run and its jobs, or the comparison of two rows of row-comparison; write the one read in the store task and its design.yaml

## A store test of the order of a kept list uses three items that no sort of their fields orders
- Type: pattern
- Recorded: 2026-12-03
- Observed: task 2 — See the commits that an environment does not have yet
- Learning: Hand-written commit fixtures of gh-pipeline list their SHAs newest first, which is also descending SHA order, so the test that Store.CommitsBehind gives the newest commits behind in the order of the read passed with ORDER BY sha DESC (audit round 2 of commits-behind-list, medium). A list of three items whose position order is neither ascending nor descending by SHA, subject or author fails a test for every other ORDER BY; check it by hand, because clerk mutants changes no SQL text. See [[A test of a sort over the values of a Go map lists three items in an order that no rotation sorts]].
- Apply when: Writing a test of a keep or a read of store.Store that keeps a list in a position column, such as newest_commits_behind, the jobs of a run or the approvals of a run, or a fixture of commits newest first

## A field of internal/view that holds the name of a row is named for the name, not for its query key
- Type: convention
- Recorded: 2026-12-03
- Observed: task 3 — See the commits that an environment does not have yet
- Learning: commits-behind-list planned chosenRows.behind, named after its query key, and shownCommitsBehind.Row, a name string; the design check and both audit rounds raised them, because behind already names a pipeline.CommitsBehind in the view and row names an environmentRow. The fix took two git filter-branch renames over six commits: listedRowName, RowName and the parameter rowName. The query key can stay behind on the wire; the Go name says what it holds.
- Apply when: Planning or naming a field, a parameter or a template field of internal/view that holds the name of a row of the environments page, or a query value that names one, such as the two chosen rows of row-comparison (chosenRows.first and chosenRows.second) or shownComparison.First and Second

## A stop at a share of the rate limit for reads that pages start at the same time counts the unanswered calls of each installation
- Type: recurring-finding
- Recorded: 2026-12-03
- Observed: task 3 — See the commits that an environment does not have yet
- Learning: row-comparison planned its stop as a copy of backfiller.refuseAtHalfOfTheLimit, which reads the rate limit and then makes its read, one at a time. Pages run at the same time: audit round 1 reproduced 20 parallel pages of one new pair that sent 40 compares from 2,502 calls left. The fix counts each compare that GitHub has not answered yet as a used call, under the lock, after the read of the rate limit (comparisons.startCompare). Round 2 then found that one count for the whole board refused an installation for the compares of another, because github.RateLimits keeps one limit for each installation, so the count is keyed by the installation ID.
- Apply when: Planning or building a read of GitHub in gh-pipeline that pages, viewers or deliveries can start at the same time and that stops at a share of the rate limit, such as the comparison of two rows, a read on demand, or a later page that reads GitHub; write the count of unanswered calls for each installation as a criterion

## The metrics test of the read of the worker fails about 3 times in 400 runs
- Type: constraint
- Recorded: 2026-12-03
- Observed: See the commits that an environment does not have yet
- Learning: TestMetrics/rate_limits_of_the_installations/the_read_of_the_worker_gives_the_rate_limit_of_the_installation_of_its_repository fails with '"[]" should have 2 item(s), but has 0' about 3 times in 400 runs, on main at 1af89ab and on the branch of row-comparison alike (go test -run with -count=400). A run that changed no code of the worker or the metrics, and sees it fail once, has met this rate and not a defect of its change.
- Apply when: A run of gh-pipeline sees TestMetrics fail once in task test:unit, in a check of each commit after folds, or under -race, above all when its change does not touch internal/server/worker.go, metrics.go or the rate limits of the installations

## A synctest test of parallel reads with a GitHub App holds the path under test, not every request
- Type: pattern
- Recorded: 2026-12-03
- Observed: task 2 — See the commits that an environment does not have yet
- Learning: ghinstallation.Transport holds a sync.Mutex while it asks GitHub for an installation token. In row-comparison, a test that made the fake GitHub hold every request (fakeGitHub.hang) while the page made two compares at the same time hung in real time: the second read waited on that mutex, which is not durably blocked, so the fake clock of testing/synctest stopped. A transport that holds only the compares (gitHubThatHoldsCompares in comparisons_test.go) lets the token request end, and the test then times out on the fake clock.
- Apply when: Writing a test of internal/server in testing/synctest that holds or hangs requests of the fake GitHub while two or more reads with an installation token of the App run at the same time, such as the two compares of a comparison or parallel pages

## A new field of pipeline.Job that the store keeps goes into the existing poll tests, not into copies of them
- Type: recurring-finding
- Recorded: 2026-12-03
- Observed: task 2 — see-the-step-that-failed-and-its-errors/failed-steps
- Learning: In failed-steps, two new poll tests copied the test 'a changed answer ... that holds only what the store holds ... keeps nothing and sends no update' and the test of the newer state of each job, with only the failed step and the count of steps added; the audit raised them as redundant tests (round 1, low, quality), because the poll has no branch on the new field and Store.JobAsKept is the only place that can drop it. Commit 4906126 had done it right for the creation time: it gave a job of the existing fixture the field and added the field to the test name. A by-hand break of JobAsKept still fails the folded test, as long as the fixture gives the field a value that is not zero.
- Apply when: Decomposing or building a task of gh-pipeline that adds a field to pipeline.Job or pipeline.Run that store.Store keeps and internal/poll compares with Store.JobAsKept or ==, such as a time, a count or a step of a job; write in the breakdown which existing poll test takes the field, rather than 'tests in the group passes with answers that hold what the store holds'

## In gh-pipeline, failed names the state failure only, and a set of failed and cancelled jobs names both
- Type: convention
- Recorded: 2026-12-03
- Observed: task 2 — us-025-failed-step-details
- Learning: pipeline.Failure, Job.FailedStep and Job.FailedBeforeFirstStep use failed for the state failure only, and the design of failed-step-details gave the word failed job that meaning. Its plan still named the list of the jobs that failed or that GitHub cancelled shownFailedJob and jobBoxDetails.FailedJobs, and the audit raised one word for two concepts; the code says shownFailedOrCancelledJob and FailedOrCancelledJobs. Unsuccessful is no fix: a skipped job is not a success either.
- Apply when: Naming a type, a field, a template class, a test helper or a docs word of gh-pipeline for a set of jobs or runs that holds more than the state failure, such as the failed and cancelled jobs of the details of a box of jobs, or planning one in a design.yaml

## A text in place of the status of a box of the graph shows at most 21 columns
- Type: constraint
- Recorded: 2026-12-03
- Observed: task 5 — see-which-run-holds-the-concurrency-group-that-a-run-waits-for-group-names
- Learning: The box of a run and the box of one job cut the text in place of their status or run time at 21 columns (workflowNameColumns, jobNameColumns), and their time line has no room for more beside the link ↗. In group-names, "Waits for deploy-production" (27) showed as "Waits for deploy-pro…" with the whole text only in the title, the story's own example, and the audit raised it as medium runtime; "Replaced by a newer run" has 23.
- Apply when: Planning or building a text that a box of the graph of internal/view shows in place of its status or run time, such as a wait, a replacement or a new state; count its columns, and write the cut form in the criterion and the docs when it passes 21

## declarationMatching gives a job of a reusable workflow the declaration of its caller job
- Type: constraint
- Recorded: 2026-12-03
- Observed: task 3 — see-which-run-holds-the-concurrency-group-that-a-run-waits-for-group-names
- Learning: Workflow.declarationMatching matches a job named "<caller> / <called>" to the declaration of its caller job, so a key of a job read through it gives a job of a reusable workflow the key of the caller. In group-names the audit raised that as medium runtime for concurrency, because a called job can wait for a key of the reusable workflow that the board does not read; the fix returns nothing when matched.calledName is set, and the caller job named alone keeps its key.
- Apply when: Adding to internal/workflow a value that a job gets from a key of its YAML job, such as concurrency, timeout-minutes, runs-on or if, or planning one; decide what a job of a reusable workflow gets

## A test that a concurrency key gives no name puts text around its expression
- Type: pattern
- Recorded: 2026-12-03
- Observed: task 2 — see-which-run-holds-the-concurrency-group-that-a-run-waits-for-group-names
- Learning: values.groupOf gives a group with an empty name and a group with no name as the same pipeline.ConcurrencyGroup{}, so a mutant that turns a failed evaluation into null or an empty text passes a test whose key is the expression alone. In group-names twelve such rows lived until each key of the no-name tests got the text deploy- around its expression, and a key of 1,001 bytes of empty expressions needed a letter after them.
- Apply when: Writing a test of internal/workflow/values.go, or of another evaluator of gh-pipeline where a failed evaluation and an empty result compare equal, such as a new function, a value of a run or a bound

## An evaluator over the expression tree of actionlint is not low certainty by itself
- Type: recurring-finding
- Recorded: 2026-12-03
- Observed: task 2 — see-which-run-holds-the-concurrency-group-that-a-run-waits-for-group-names
- Learning: group-names planned the evaluation of GitHub expressions over the ExprNode tree of actionlint as low certainty, because no code of the repository evaluated one; it went green on the first attempt with a clean lint. The work was in the tests: about 20 mutant rows to close, and three audit findings about bounds and values, not about the evaluation.
- Apply when: Assessing the certainty of a task of gh-pipeline that extends internal/workflow/values.go, such as the branch values of head-branches, a new function or a new operator

## clerk finish does not check gofmt, so run gofmt -l before it
- Type: constraint
- Recorded: 2026-12-03
- Observed: task 5 — see-which-run-holds-the-concurrency-group-that-a-run-waits-for-group-names
- Learning: clerk finish of group-names task 5 passed its lint with a struct of internal/view whose fields a new longer field had left unaligned, and only the commit agent saw it; the fix needed a fold into the task commit. A new field longer than the others re-aligns the whole struct.
- Apply when: Adding a field to a struct, or any Go change, in a task of an implement run of gh-pipeline, before clerk finish

## The fakes of GitHub in internal/server and internal/poll serve head_branch from Run.HeadBranch
- Type: constraint
- Recorded: 2026-12-03
- Observed: task 2 — see-which-run-holds-the-concurrency-group-that-a-run-waits-for
- Learning: runJSON in setup_test.go and fake_github_test.go serves head_branch from RunOfCommit.Run.HeadBranch, and answerRuns takes a pipeline.Run with no RunOfCommit.Branch at all; the breakdown of head-branches said that a fixture gives a run its head branch through Branch, which was false for the runs of a commit. A poll fixture of a push run that sets Branch sets the same HeadBranch (onBranch in repository_poller_test.go), as GitHub gives one head_branch for both.
- Apply when: Planning or writing a fixture of internal/server or internal/poll that gives a run a branch for the branch selector or a head branch for a concurrency key, or changing runJSON of either fake

## Two runs that each take the next store version both write const version = N, and git merges that line with no conflict
- Type: constraint
- Recorded: 2026-12-03
- Observed: task 2 — see-which-run-holds-the-concurrency-group-that-a-run-waits-for
- Learning: head-branches and error-annotations (another story) both moved internal/store/store.go from version 12 to 13 at the same time; a rebase or merge of the second takes the identical line with no conflict, so only the version tests and the versions sentence of docs/server.md can show the clash, and a board whose store one of them made at 13 is never rebuilt for the column of the other.
- Apply when: A run of gh-pipeline changes const version of internal/store while another run of any story also does, or an orchestrator lands the second of two store changes; check const version against main before the land and take the next number

## A new field of a run that a rule of the page reads needs one view test with the field set
- Type: pattern
- Recorded: 2026-12-03
- Observed: task 3 — see-which-run-holds-the-concurrency-group-that-a-run-waits-for
- Learning: head-branches tested the head branch in the client, the store and internal/workflow, and no test followed it from the store through internal/view to the graph; the match-request step added the case 'a name from the head branch of the run' to TestCommitsView, which fails when the store drops head_branch or the values lose github.ref.
- Apply when: Decomposing a deliverable of gh-pipeline that adds a field of a run or a job from GitHub for a rule that an existing page part shows, such as the name of a concurrency group, a holder or a replacement; plan one internal/view test case with the field set beside the unit tests of each layer

## In the zsh of the runs, an unquoted variable is one word
- Type: constraint
- Recorded: 2026-12-03
- Observed: see-which-run-holds-the-concurrency-group-that-a-run-waits-for
- Learning: zsh does not split an unquoted $pkgs into words, so 'go test -tags=unit $pkgs' with a list of packages fails with '[setup failed]' for the whole list as one path; use ${=pkgs}, or an array.
- Apply when: Passing a list of packages, files or commits held in a shell variable to a command in a run of gh-pipeline, such as the check of each commit in a scratch worktree before the land

## A read that keeper.KeepRun makes only for a new run is lost after a store error, and a read after each keep costs calls at each poll start
- Type: constraint
- Recorded: 2026-12-03
- Observed: task 4 — us-025-error-annotations
- Learning: A retry of a delivery after an error of the store sees the run as held, so mustReadFromGitHub is false and a read gated on a new run or attempt never happens again: the plan of error-annotations gated the read of the annotations of failed jobs that way, against its own criterion that the annotations are kept when the store works again. The fix asks the store after each keep of a run what is left to read (AnnotationsToRead), as MustReadApprovals does. That has a cost to plan for: the first pass of the poll after a start keeps every run of the newest 100 and of the runs in progress, so it makes the read for each of them that the store says is left, at each start, and an App that GitHub refuses pays 1 call and 1 WARN line for each such run.
- Apply when: Decomposing or building a read of GitHub that keeper.KeepRun of internal/server makes after the keep of a run, such as the annotations, the approvals or a check run of its jobs, or a criterion that a retry after a store error keeps what such a read gives; write the gate from the store and give the cost of the first pass of the poll in the docs task

## A store keep of a JSON list names its held type in the planned design
- Type: pattern
- Recorded: 2026-12-03
- Observed: task 3 — us-025-error-annotations
- Learning: store.Store keeps a list in one TEXT column as JSON through a held type of its own with JSON tags, such as heldReviewer for the reviewers of an approval and heldAnnotation for the error annotations of a job, and converts it to the pipeline type with a struct conversion. The planned design of error-annotations named the table and the pipeline types but not heldAnnotation, so clerk finish refused task 3 on design-unplanned-type and the run paid a design check for a type that the precedent already called for.
- Apply when: Planning a design.yaml or a task of gh-pipeline that adds a column of store.Store holding a list or an object as JSON, such as the annotations of a job, the reviewers of an approval or a list of steps; name the held type in the planned design

## In internal/view, the class message is the note of the board, so text from GitHub in a template takes another class
- Type: convention
- Recorded: 2026-12-03
- Observed: task 2 — us-025-annotation-details
- Learning: board.css gives .message the red box of the notes of the board (the token problem, the note of failed reads, the lost connection). annotation-details first wrapped the message of an error annotation in class="message": every view test passed, and only a screenshot showed red boxes over the paths. The code says annotation-message and path-and-line.
- Apply when: Naming a CSS class of a template of internal/view for text from GitHub or a part of a page, such as a message, a path, a title or a comment; search board.css for the class before you use it, and look at the page in a browser

## clerk design corrections does not show a rename of a field or a rename by an audit fix, so check the plan of a later deliverable against the code
- Type: constraint
- Recorded: 2026-12-03
- Observed: us-025-annotation-details
- Learning: The plan of annotation-details named shownFailedJob, jobBoxDetails.FailedJobs and pipeline.Annotation.Address. failed-step-details renamed the first two to shownFailedOrCancelledJob and FailedOrCancelledJobs in an audit fix, and error-annotations wrote the field as URL; clerk design corrections of error-annotations gave only its note heldAnnotation. Search the code for each type and field that the plan names before the bind, and correct the plan in its own commit.
- Apply when: Adopting or binding a deliverable of gh-pipeline whose tasks.md or design.yaml names types, fields or line references of code that an earlier deliverable of the story added, at the decompose step

## A page test of a list in the order of GitHub keeps items that no sort of their fields orders
- Type: pattern
- Recorded: 2026-12-03
- Observed: task 2 — us-025-annotation-details
- Learning: The view test of the error annotations kept 'import …' at line 43 before 'undefined …' at line 118, and case_01 to case_10: a sort by message in newShownFailedOrCancelledJob passed every test (audit of annotation-details, medium). The fixture now puts first the item that is last by message, by path and by line. See [[A store test of the order of a kept list uses three items that no sort of their fields orders]].
- Apply when: Writing a test of internal/view or internal/cli that a page or an output shows a list in the order of GitHub or of the store, such as the error annotations of a job, the reviewers of an approval or the needs of a job

## A new index of store.Store needs CREATE INDEX IF NOT EXISTS at each open, because the schema runs only at a new version
- Type: constraint
- Recorded: 2026-12-03
- Observed: task 1 — us-024-group-holders
- Learning: rebuildOlderTablesIn runs the statements of schema only when PRAGMA user_version differs from const version, so an index added to schema alone never reaches a store of the current version, and a new version drops the backfill tables and reads every repository again. In group-holders, the read of the runs that can hold a concurrency group filtered runs by status, which only runs_of_commit (repository_id, head_sha) indexed, and audit round 2 measured a scan of every run of the repository on each page with a wait (1.4 s at 300k runs under -race); the fix keeps runs_by_status in schema and runs the same CREATE INDEX IF NOT EXISTS at each open of a store of this version, with a store test of the query plan.
- Apply when: Planning or building a read of store.Store that filters or orders a table by a column that no index of schema starts with, such as runs by status or by created_at (replaced-runs: runs created between two times), or adding an index to the store without a new version

## A link to the details of a run that the board found outside the pipeline of the selected commit answers 404 for an other run on its SHA
- Type: recurring-finding
- Recorded: 2026-12-03
- Observed: task 3 — us-024-group-holders
- Learning: The page of a commit answers /runs/<id> and /jobs/<id> only for a run of its pipeline at every depth, so a run of the events schedule, issue_comment, pull_request_review, pull_request_review_comment or dynamic, or a run downstream of one, has no details page. In group-holders, audit round 1 reproduced the 404 for a holder of a concurrency group read from the runs of the repository; the fix links a holder with pipeline.Run.HasOtherRunEvent to its run or job on GitHub, and a workflow_run run that such a run started still gets a 404 link, because telling it apart needs the runs of the commit of the holder.
- Apply when: Planning or building a link of internal/view to the details of a run or a job that the page reads from other commits, such as the holder of a concurrency group, the newer run that replaced a run (replaced-runs), or any run from Store.RunsThatCanHoldConcurrencyGroups or a read of runs across commits; write the other runs on the SHA as a criterion

## A value from the YAML key of a job is one value for all the jobs of a box of jobs
- Type: pattern
- Recorded: 2026-12-03
- Observed: task 4 — us-024-group-holders
- Learning: The jobs of one box share one YAML job, so a value that the board evaluates from its key, such as the concurrency group, is the same for each job: the evaluator knows no matrix value, so a key with matrix.* gives each job the same group with no name. In group-holders, task 4 planned the groups of a box as a list with each group once in the order of the jobs; clerk mutants showed that no input reaches the dedupe, and the details now show the group of the first waiting job.
- Apply when: Decomposing or building the details of a box of jobs in internal/view for a value of the YAML key of its jobs, such as a concurrency group, a timeout or runs-on; plan one value for the box, unlike the approvals, whose environment can differ by matrix value

## A page read of the runs in the time span of each of several items keeps the newest runs of each span and reads each run once
- Type: recurring-finding
- Recorded: 2026-12-03
- Observed: task 1 — us-024-replaced-runs
- Learning: In replaced-runs, the page read the runs created in the replacement span of each cancelled run. A read for each span read the same runs again for each run of one commit (audit round 1, medium), and one bounded read of the merged spans cut the replacement of an earlier run when a busy later span filled the bound (round 2, medium). Store.RunsCreatedIn takes every span in one call, finds the 100 newest row IDs of each span, then reads each run once with its jobs and groups; each span keeps its newest runs because GitHub creates the newer run 1 to 2 seconds before the cancel.
- Apply when: Planning or building a read of store.Store that a page makes for each run, job or other item over a span of time, such as the runs created before the end of each cancelled run, or a window around each deployment; write in the store task the bound of each span, which end of the span the rule needs, and the one read of each run

## go test -run splits its pattern at each slash, so a group of two subtest paths runs no test
- Type: constraint
- Recorded: 2026-12-03
- Observed: us-024-replaced-runs
- Learning: At the match-request step of replaced-runs, -run 'TestCommitsView/(graph/x|details/y)' matched no test and printed ok with [no tests to run], so the break of the headline criterion passed for the wrong reason. Run one -run pattern for each subtest path, with -v, and check that the --- FAIL lines name the tests that the break must fail.
- Apply when: Breaking a criterion to prove that its test fails, at the build step or the match-request step of a gh-pipeline run, or any go test -run with alternatives across subtest levels

## A list newest first by deployment ID is not in the order of its shown times
- Type: recurring-finding
- Recorded: 2026-12-04
- Observed: task 2 — us-027-deploy-history
- Learning: The deploy history of deploy-history took the time of its oldest deploy from the last line of a list newest first by deployment ID. A deployment shows the time of its newest status, so an older ID can show a later time, and audit round 1 reproduced a sentence later than another line of the table (medium, runtime); the sentence now takes the earliest time of the lines.
- Apply when: Showing an oldest, newest or since time, or a span, of a list of deployments or runs of gh-pipeline that is in the order of the IDs, such as the sentence of the oldest deploy, the header of a list or a range of the timeline

## In gh-pipeline code, Result, RunName and deploy are taken words
- Type: convention
- Recorded: 2026-12-04
- Observed: task 2 — us-027-deploy-history
- Learning: Pipeline.Result gives the outcome of a pipeline only when every run has ended, RunName is the display title of a run from run-name, and Go names use deploy for the deploy job and Deployment for a shown deployment (shownNewerDeployment). The planned design of deploy-history named Deployment.Result (a state also while in progress), shownDeploy and shownDeploy.RunName (a workflow name); audit round 1 raised all three, and the fixes are Deployment.WasLive, shownDeployment and WorkflowName.
- Apply when: Naming or planning in a design.yaml a method, a type or a field of internal/pipeline or internal/view for the state or the outcome of a deployment or a run, the name of a run, or one deployment that a page shows

## A store read for each listed item of a page part needs its precedent in patterns_to_follow
- Type: recurring-finding
- Recorded: 2026-12-04
- Observed: task 2 — us-027-deploy-history
- Learning: Audit round 1 of deploy-history raised one Store.Commit read for each deploy of the history, and a second read of every deployment of the repository, as medium runtime performance findings, which earn a further round. Both have a precedent on the same page, commitListOf reads Store.Commit for each of 100 commits behind and Store.Deployments reads every deployment at each load, but the tasks did not list them in patterns_to_follow, so no lens compared them; the run declined both with those precedents.
- Apply when: Decomposing a page part of internal/view that reads the store once for each listed item, or reads every row of a repository to show some of them, such as links through environmentsView.addressOfCommit or a read beside Store.Deployments; put the method of the page that makes the same read, such as commitListOf, in patterns_to_follow of that task

## A new read of the backfill that ends in a store keep needs a test where the store refuses that keep
- Type: recurring-finding
- Recorded: 2026-12-04
- Observed: task 1 — us-027-live-before-commits
- Learning: live-before-commits added a backfill read that ends in Store.KeepDeployedCommit and tested each GitHub refusal, but no store refusal of its keep; audit round 1 (medium) showed that backfiller.keep can drop the err of the new read and the suite stays green, so a regression marks the repository backfilled without the commit. clerk mutants made no such mutant, because its operators do not remove err from cmp.Or(err, readErr); a SQLite trigger that refuses the insert of that one SHA kills it.
- Apply when: Planning or building a new read of the backfill, the poll or the keeper of internal/server whose result a store keep writes, such as the commit of a deployment, an opened commit or a deploy job; name a store refusal of that keep as a criterion beside the GitHub refusals

## A form of the commits page names no action, because the script of the board moves the address with pushState
- Type: recurring-finding
- Recorded: 2026-12-04
- Observed: task 1 — us-022-commit-box
- Learning: board.js selects a run or a job with a fetch, swaps the parts and calls history.pushState, so an address that the first render writes into the page, such as a form action, is stale after a selection: the first form of commit-box sent a failed find to the path of the first load and lost the selected run (audit round 1, medium runtime). A form with no action attribute is sent by the browser to the address that the page shows, also after pushState (checked in headless Chrome).
- Apply when: Adding a form, a link or another control to the page of a repository or of a commit of gh-pipeline that must act on the address that the page shows, above all one outside the parts that an update swaps

## A read of GitHub that a page waits for and whose answer the board keeps nowhere ends with the request
- Type: recurring-finding
- Recorded: 2026-12-04
- Observed: task 2 — us-022-commit-box
- Learning: context.WithoutCancel with gitHubCallTimeout fits a handler read whose answer the board keeps, such as a comparison of two rows; a find of commit-box keeps nothing, so its detached read held a call of the shared stop at one half for up to 10 s after the viewer left and refused the next find (audit round 1, medium runtime). Such a read uses context.WithTimeout(r.Context(), gitHubCallTimeout), and the page returns at once when r.Context().Err() is set after the failed read, as environments_view.go does; without that check the page built itself on the cancelled context and logged store errors with a 500 (audit round 2, medium runtime).
- Apply when: Adding to internal/server or internal/view of gh-pipeline a read of GitHub that a page waits for, such as a find, a read on demand or a lookup; decide context.WithoutCancel by whether the board keeps the answer

## In internal/view and internal/server, box, viewer and page read are taken words
- Type: convention
- Recorded: 2026-12-04
- Observed: task 1 — us-022-commit-box
- Learning: box names a box of the graph (layout.RunBox, layout.JobBox, a box of jobs), so the control that opens a commit is a form (commitForm, as comparison-form), although the story US-022 says box; viewer names the signed-in person and github.Viewer, so the type for the calls that pages make is onDemandCalls; page read means a page load in the docs and a page of a GitHub list in internal/github. The audit and two design checks raised these after the plan's word list chose box and pageReadStop, and the renames touched every commit of the run.
- Apply when: Writing the words list of a design.yaml of gh-pipeline, or naming a type, a field, an HTML id, a CSS class or a docs word for a control of a page, for the calls that pages make, or for anything that a story names with box, viewer or page

## A reader of GitHub that a page waits for makes its calls through onDemandCalls, which owns the clients
- Type: pattern
- Recorded: 2026-12-04
- Observed: task 4 — us-022-commit-box
- Learning: The plan of commit-box gave the stop at one half start and end and left the comparisons and the commit finder each with their own clients, lock and clientFor; the design check found two copies and a caller that could count a call against another installation. onDemandCalls (internal/server/on_demand_calls.go) holds the clients, their lock and the count of unanswered calls of each installation, and its one method call(ctx, repository, oneCall func(*github.Client) error) takes the client of the repository, reads the rate limit, counts one call and ends it; the callback makes exactly one request.
- Apply when: Planning or building a new read of GitHub in internal/server that a page waits for and that stops at one half of the rate limit, such as a read on demand, a lookup or a later page that reads GitHub

## A lock of internal/server that guards only memory is a sync.Mutex, and channelMutex is for a lock under which SQLite waits
- Type: convention
- Recorded: 2026-12-04
- Observed: task 4 — us-022-commit-box
- Learning: clerk mutants turns make(channelMutex, 1) into a capacity of 2, and no synctest test can hold a lock whose sections only read and write maps, so such a guard row lives with no honest accept; channel_mutex.go exists because SQLite waits on the fake clock of testing/synctest under the lock of the backfiller. commit-box uses sync.Mutex in the finder, in onDemandCalls and in comparisons, where no section waits on the store, the clock or GitHub, and a -race test of two pages at the same time fails when the lock is gone.
- Apply when: Adding a lock to a type of internal/server of gh-pipeline, or closing a LIVED INTEGER_INCREMENT row of clerk mutants on make(channelMutex, 1)

## Fold fixes that span several task commits by rebuilding each commit from its own tree
- Type: pattern
- Recorded: 2026-12-04
- Observed: us-022-commit-box
- Learning: In commit-box, audit and design-check fixes changed lines that tasks 1 to 4 each added in commit_finder.go, commit_input.go and commit_finder_test.go, and a rename of box to form touched all five commits. A script that, for each commit in order, reads its tree into a temporary index (GIT_INDEX_FILE and git read-tree), writes each file as a transform of that commit's own version (git hash-object -w and update-index --cacheinfo), and makes the commit with git commit-tree, the original message and the original author, folded three sets of fixes with no conflict. Check that git diff <new tip> --stat is empty against the working copy, vet and test each new commit in a scratch worktree, then git reset to the new tip.
- Apply when: Folding audit or design-check fixes, or a rename, into the task commits of a gh-pipeline run when the fixed lines were added by more than one task commit, or when clerk fixup mark is ambiguous or a replay conflicts

## A GET of a page of the board that writes to the store needs a check of Sec-Fetch-Site, because the cookie of the sign-in is SameSite=Lax
- Type: recurring-finding
- Recorded: 2026-12-04
- Observed: us-022-opened-commits
- Learning: The plan of opened-commits let a find on a GET keep an opened commit, and argued that the stop at one half of the rate limit and the bound of 100 limit what links can cause; audit round 1 (medium runtime, security) reproduced that a page on another site makes the browser of a signed-in viewer (SameSite=Lax, sign_in.go), or any browser in the local mode, keep commits and trim the opened commits of other viewers. The fix keeps only when Sec-Fetch-Site is same-origin or none, or absent, and shows a request from another site the input with a message to select Open; the mark of a branch to backfill on the GET ?branch= of US-018 has the same weakness and stays open.
- Apply when: Planning or building a page of internal/view that writes to the store or starts a backfill on a GET, such as a find that keeps a commit, a mark of a branch to backfill or a query value that changes state; write the rule for a request from another site as a criterion

## A keep of store.Store that can keep nothing returns whether it kept, and the backfiller signals only then
- Type: pattern
- Recorded: 2026-12-04
- Observed: us-022-opened-commits
- Learning: In opened-commits the view read Store.Commit before Store.KeepOpenedCommit to skip a held commit, and the backfiller signalled its loop after each keep; audit round 1 raised the copy of the rule (architecture-principles 8), and round 2 raised that no test pinned the conditional signal (medium). Store.KeepOpenedCommit returns kept, as MarkWaitingBranchToBackfill returns marked; a server test holds a backfill that stopped, makes a keep that keeps nothing, and checks that GitHub got one read; clerk mutants makes no mutant that signals always, so run the proposal if kept -> if true.
- Apply when: Planning or building a keep or a mark of store.Store whose caller signals the loop of the backfiller or sends an update, such as the keep of an opened commit or the mark of a branch or a repository to backfill

## In internal/store, ToBackfill names a row that waits for its backfill, and ErrLeftTheStore names only a repository that left
- Type: convention
- Recorded: 2026-12-04
- Observed: us-022-opened-commits
- Learning: The plan of opened-commits named the flag HeldCommit.WaitsForBackfill, named the keep that also ends the backfill KeepOpenedCommitRuns, and wrapped ErrLeftTheStore for an opened commit that a trim removed; audit round 1 raised each as a naming finding. The flag is ToBackfill, the word of HeldBranch.ToBackfill and of each ...ToBackfill read; the keep is KeepOpenedCommitBackfill; the opened commit has its own sentinel ErrOpenedCommitLeftTheStore.
- Apply when: Naming a flag, a read, a keep or a sentinel error of store.Store for a row that waits for a backfill, that ends one, or that leaves the store during one, or writing those words in a design.yaml
