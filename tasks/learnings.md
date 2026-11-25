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
- Observed: task 3,4 — list-every-run-and-job-of-a-commit-in-the-terminal-commit-of-a-ref
- Learning: go-gh reads its config one time for each process, so TestMain in internal/cli/root_test.go points GH_CONFIG_DIR at a config whose http_unix_socket is one fixed path, and each test starts its own fake GitHub on that socket with newFakeGitHub. useSession clears the gh variables and sets GH_PATH to a missing file, so no test calls the real gh auth token; a GH_CONFIG_DIR that a test sets after the first read has no effect.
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
- Observed: task 1,3 — list-every-run-and-job-of-a-commit-in-the-terminal-commit-of-a-ref
- Learning: Tasks 1 and 3 of commit-of-a-ref were rated low certainty only because they added go-github and go-gh, and both went green in one attempt with a clean lint: go-github v93 takes options and an http.Client, and go-gh gives the session client and a test seam through http_unix_socket. Rate such a task by the API surface it uses, not by the new import.
- Apply when: Assessing the certainty of a task that adds or first uses go-github or go-gh in gh-pipeline

## Pass --integrate to the first clerk land
- Type: constraint
- Recorded: 2026-11-25
- Observed: list-every-run-and-job-of-a-commit-in-the-terminal-commit-of-a-ref
- Learning: With --integrate in the request, bare clerk land read only the repo settings (integrate_source: default), archived the breakdown, did not integrate, and moved the run to the learn step; clerk land --integrate then refused. Pass 'clerk land --integrate' on the first call, or set integrate in tasks/clerk.json.
- Apply when: Landing an implement run in gh-pipeline whose request says --integrate
