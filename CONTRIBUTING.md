# Contributing

Thanks for helping. Keep changes small and focused.

## Setup

- Go (version in `go.mod`), no cgo. Dependencies are vendored in `vendor/`.
- Run `python3 scripts/fake8111.py 18111` and `go run ./cmd/lovethunder -mock -open` to try
  changes without the game or a toy.

## Before you open a pull request

```sh
gofmt -l cmd internal          # must print nothing
go vet ./... && GOOS=windows go vet ./...
go test -race ./...
```

- Add or update tests for what you change (HUD lines go in `internal/wt/testdata`).
- After changing `go.mod`, run `go mod vendor` and commit `vendor/`.
- Safety first: never remove the cap, the time limit on commands, the STOP latch, or the
  panel's localhost / CSRF checks. Changes there need a clear reason and tests.
- Do not add telemetry, accounts, or network calls beyond 8111, the Lovense local API and the
  optional update check.
- Do not commit configs, logs or diagnostics that contain your nickname or IP addresses.

## Reporting bugs

Open an issue with the bug template and paste the redacted output of **Copy diagnostics**
(panel > Diagnostics, or `lovethunder -diagnose`). Security problems: see [SECURITY.md](SECURITY.md).

By contributing you agree that your work is released under the MIT License of this project.
