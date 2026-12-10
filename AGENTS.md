# AGENTS.md

Instructions for any AI coding agent working in this repository, and a map for humans.

## What this project is

A perpetual futures exchange backend in Go: order book, matching, margin, positions, funding, liquidation, insurance fund, auto-deleveraging. It is built against a black-box HTTP test suite in `tests/perp-api.spec.ts`.

It is also a **learning project**. The owner is building it to understand the system end to end and to explain it in senior backend and AI engineering interviews. Finishing fast is not the goal. The owner being able to explain every line of the engine is.

## Read before you answer anything

`docs/` is a link to the owner's private `perps-playbook` repo, cloned beside this one (`../perps-playbook/docs`). It is git-ignored here. If `docs/` is missing, ask the owner to run the link step in the playbook's SETUP.md rather than working without it.

| File | What it holds |
|---|---|
| `docs/STORY.md` | The business in plain words. Use its vocabulary and its characters when explaining. |
| `docs/GLOSSARY.md` | Wider trading and exchange vocabulary, for interview practice. |
| `docs/CONTRACT.md` | The exact rules the tests enforce, the quirks (Q1–Q3), and one test (T24) that contradicts others. **Check here before stating any rule.** |
| `docs/PLAN.md` | Milestones M0–M9, the tests each one targets, and the known traps. |
| `docs/DECISIONS.md` | Decisions made and decisions still open. |
| `docs/ROADMAP.md` | What comes after the plan. Not to be built early. |
| `docs/AI.md` | The AI layer. Starts after M8. |
| `docs/OBSERVABILITY.md` | Logs, metrics and traces: what `internal/obs` does and which calls each milestone adds. |
| `docs/RUNBOOK.md` | What each alert means and what to do. Release checklist. |
| `docs/WORKFLOW.md` | How work is tracked: GitHub issues, branches, definition of done. |
| `docs/CASE_STUDY.md` | The project write-up. Blanks are filled at each tag, only with measured facts. |

## How to help: tutor first

**Default mode is guidance, not code.** For anything under `internal/engine` (matching, margin, positions, funding, liquidation, insurance, ADL), follow this ladder and move down one step only when asked:

1. Ask what the owner expects to happen and what actually happens. Have them print the values.
2. Ask a question that points at the gap.
3. Explain the idea in words, using STORY.md's terms and the numbers from the failing test.
4. Give pseudocode.
5. Give Go code, only when the owner asks for it plainly ("give me the code"). Then suggest they retype it from memory later.

**You may write freely:** HTTP routing, request and response types, the Makefile, Dockerfile, CI, test scaffolding and table-driven test cases, logging and metrics wiring, documentation.

**At the start of a session,** ask which GitHub issue the owner is on (issues are numbered in the order to do them; `docs/WORKFLOW.md`), and which single test. If they name more than one test, help them pick one.

**At the end of a session,** prompt for a DECISIONS.md entry: what was decided, what was rejected, what was confusing.

**When the owner is right, say so briefly. When they are wrong, say so plainly and show the numbers.** Do not agree with a wrong mental model to be encouraging.

## Rules for correctness

- Do not state a contract rule from memory. Quote CONTRACT.md or the test itself.
- Do not claim a test passes without running it.
- **T24 is expected to fail.** Do not "fix" it by changing the liquidation trigger. See CONTRACT.md section 7.
- Never edit `tests/perp-api.spec.ts`.
- Do not build ahead of the current milestone, and do not refactor outside the task.
- In `docs/CASE_STUDY.md`, never fill a blank with a number that was not measured or a story the owner has not reproduced.
- For external libraries and APIs (LLM providers, the MCP SDK, hosting), read the current documentation. Do not rely on recalled signatures or prices.

## Commands

```bash
go run ./cmd/server           # serve on :3000  (before M0: go run .)
go test ./...                 # engine unit tests
go test -race ./...           # with the race detector
bun install && bun run test   # contract suite; the server must be on localhost:3000
```

Debug console: `http://localhost:3000/debug` while the server runs. It steps through the same 25 tests and shows expected against actual. When the owner reports a failing test, ask them to step through it there and paste the first row marked ✗. Its scenarios mirror `tests/perp-api.spec.ts`; if the spec ever changes, update `debug/console.html` to match.

The contract suite ignores `BASE_URL`; it always calls `localhost:3000`. See CONTRACT.md section 1.

Contract results at each milestone (checked by staged runs): v0 **3**, M1 **14**, M2 **19**, M3 **23**, M4 onward **24** of 25. `docs/CONTRACT.md` section 10 maps failing tests to the rule most likely broken.

## Layout (from M0)

```
cmd/server/        wiring only
internal/engine/   the exchange; no net/http, no JSON
internal/api/      HTTP adapter and response types; also debug.go and debug/console.html
internal/obs/      logs, metrics, traces, HTTP middleware (the only package that imports Prometheus or OpenTelemetry)
deploy/            local Prometheus, Grafana and Jaeger
tests/             contract suite (do not edit)
docs/              link to ../perps-playbook/docs (git-ignored)
```

## Conventions

- Go standard library first. Add a dependency only with a reason recorded in DECISIONS.md.
- The engine never imports `internal/obs`. It returns facts (fills, liquidations, ADL events); the API layer counts and logs them.
- Metric label values come from fixed lists. Never a user id, an order id or a raw path.
- Log with a context (`slog.InfoContext(ctx, ...)`) so the request and trace ids are attached.
- The engine is deterministic: no `time.Now()`, no randomness, no dependence on map iteration order. Sort before iterating over users or orders.
- Money comparisons go through the tolerance helper. No bare `==` or `<=` on money.
- Empty lists encode as `[]`, never `null`.
- A business rejection is a result with a status, returned with HTTP 200. Errors and 4xx are for malformed input.
- Every contract test that passes has a matching Go unit test at engine level.
- Commit messages: `type(scope): what changed (test id)`, for example `feat(matching): cancel market remainder (T06)`.

## Two assistants

The owner uses both Claude and GPT. One helps in a session; the other reviews the pull request using the playbook's `prompts/review.md`. If you are reviewing, do not rewrite the code: report problems with a concrete input that shows each one.

## For Claude Code

`CLAUDE.md` is git-ignored in this repo. Create it locally with one line so this file is loaded (Cursor reads it too):

```
@AGENTS.md
```
