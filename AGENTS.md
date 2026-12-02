# AGENTS.md

Go 1.27.1. Module `github.com/Zyrexam/Bourse`. Read `README.md`. Triage in `AUDIT.md`. 

Build `go build ./...`. Test `go test ./...`. `go test -race`. `go vet`. `gofmt`. `make test`, `make up`. Protobuf `buf lint`, `make proto`. `gen/bourse/v1` generated, do not edit. `.gitignore`. 

**Style.** Match surrounding. No floats. `int64` money, `market.Price`, `market.Qty`, cents. Keep `//go:embed`, `//go:build`, `nolint`, generated markers, `shortcut:`. Comments only non-obvious why. Smallest change. No unasked scope. Read callers first. Fix root cause. 

**Tests.** `go test ./...`. Postgres tests skip without `make up` or `POSTGRES_URL`. On Windows, `internal/journal` `syncDir` `d.Sync` fails. Tests pass on Linux. `web` needs `//go:embed`. 

**Proto.** `proto/bourse/v1`. Regenerate `make proto`. `buf lint`. 

**Git.** Pause before commit, push, force-push, deploy, data deletion. Nothing committed by agent unless asked. 
