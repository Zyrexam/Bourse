# AGENTS.md

Go 1.27.1. Module `github.com/Zyrexam/Bourse`. Read `README.md`. Triage in `AUDIT.md`. Match surrounding style; smallest change; no unasked scope; read callers first; fix root cause. `.gitignore` applies.

## Project discovery (run first)

Before writing or editing code, inspect repository manifests (`go.mod`, `Makefile`, `package.json`, `pyproject.toml`, `Cargo.toml`, `.github/workflows`) to identify language, framework, architecture, and exact format/lint/typecheck/test commands.

## Build & test

- Build: `go build ./...`
- Test: `go test ./...` (also `go test -race`, `make test`)
- Lint/vet: `go vet ./...`, `gofmt`
- Full stack: `make up`
- Postgres tests skip without `make up` or `POSTGRES_URL`.
- On Windows, `internal/journal` `syncDir` `d.Sync` fails; tests pass on Linux.
- `web` needs `//go:embed`.

## Style

- No floats. `int64` money, `market.Price`, `market.Qty`, cents.
- Keep `//go:embed`, `//go:build`, `nolint`, generated markers, `shortcut:`.
- Comments only for non-obvious why. Never explain *what* code does; no "permission slip" comments justifying hacks or workarounds. Only keep compiler/linter directives (`//go:`, `//nolint`, `@ts-expect-error`), license headers, or non-obvious *why* invariants (concurrency/safety, external protocol quirks).
- Fix root causes, not symptoms: no arbitrary `sleep`, no broad empty `catch`, no unchecked casts (`any`, `interface{}`).
- Code, strict types, and tests are the single source of truth; never rely on comments or stale docs to infer behavior.
- Code, tests, and patterns beat existing hacks; match directory boundaries, naming, and error handling.

## Protobuf

- Sources in `proto/bourse/v1`. Regenerate `make proto`. `buf lint`. `gen/bourse/v1` generated, do not edit.

## Git

- Keep commits atomic (one logical change per commit). Single-line commit message, 8-12 words, what changed and why.
- Pause before commit, push, force-push, deploy, data deletion. Nothing committed by agent unless asked.

## Verification & regression loop (always on)

- Never mark a task complete based only on reading the diff. Prove behavior with deterministic checks.
- After any change or bug fix: run formatter, linter, type-checker, build, and full test suite; fix every warning and failure.
- Add a focused regression test that fails without the fix and passes with it.
- When runtime behavior or UI is involved, verify execution directly (CLI output, logs, screenshots, state checks) before finishing. Prefer a project-local verify skill if one exists.
- Turn repeat mistakes into checks: encode recurring errors into a test, type constraint, or lint rule instead of more prose.

### Driving the real app (runtime proof)

- Prefer the repo's own verify skill or harness; otherwise drive the real app yourself (browser/CDP, PTY/tmux, curl), not just the diff.
- Exercise the real user path, not internal setters or test-only endpoints. Capture the action and resulting state; verify side effects (files written, rows inserted, messages sent) alongside what is visible.
- Trust observed behavior over names. A "dry-run" may still touch network or open a browser; observe what it actually skips.
- Health-check before the first drive. Capture evidence at its named location. Clean up only what you started, never by process name; let evidence survive cleanup.
- If documented behavior and a verification map disagree, it is doc drift (fix the map) or a product regression (report it). Never paper over a regression in docs.

### Formal invariants (concurrency, retries, state machines, parsers, unsafe code)

- Tests check only cases someone thought to write. When a promise can break in rarely reached cases (bad event ordering, retries, every input up to a bound), check with a model checker (TLA+ default for ordering), code-level verifier, or property-based/generated-input tests.
- State invariants, illegal states, ordering guarantees, and failure contracts before implementing.
- A check never seen fail proves nothing. Confirm it catches a break on a deliberately broken variant, then restore.
- Never weaken a property or model to make a failing check pass. Report the counterexample in the code's own words.
- State scope honestly: what is verified, under which bounds and assumptions, what is left out. A pass covers the model or bound, not the whole system.
- Keep each check cheap to rerun with one command; record which files it covers plus the last commit it was confirmed against, so later changes trigger a recheck.
