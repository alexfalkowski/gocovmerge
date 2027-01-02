# AGENTS.md

This repository is a small Go CLI tool (`gocovmerge`) that merges multiple Go
coverage profiles into a single profile.

## Shared guidance

Use [bin/AGENTS.md](bin/AGENTS.md) for shared skills and cross-repository defaults.

## Accepted design

See the [accepted-design index](docs/agents/accepted-design.md) for the local CLI
and coverage-merge contracts.

## Repo map

- `main.go` passes the process streams and arguments to `cmd.Run` and exits with its status.
- `internal/cmd` coordinates input selection, merging, output commit, optional cleanup and diagnostics via `cmd.Run(stdout, stderr, args)`.
- `internal/parser` reads regular files in bounded parallel batches, processes other inputs individually, yields profiles in input order and tracks inputs for `-delete`.
- `internal/cover` decodes, validates, merges and writes profiles using `golang.org/x/tools/cover`.
- `internal/flag`: CLI flags and input selection.
- `internal/path`: recursive file discovery, output exclusion and cleanup of merged inputs.
- `internal/io`: stdout writer or buffered file writer committed on `Close()`.
- `internal/log`: `slog` logger constructor for CLI diagnostics.
- `bin/`: git submodule with shared build/CI tooling. Most `make` targets depend on it.

## Tooling

- Go toolchain details live in `go.mod`.
- The repo uses vendoring (`-mod vendor`).
- If the `bin/` submodule is missing, `make` targets will fail.

Useful commands:

- `make dep`: refresh dependencies and vendor state
- `make build`: build `gocovmerge`
- `make lint`: run repository linting
- `make sec`: run repository security checks
- `make specs`: run the repository test target
- `make benchmark package=internal/cmd`: benchmark the CLI with different input counts
- `make coverage`: post-process `test/reports/profile.cov`

Tests currently live in:

- `main_test.go`
- `internal/cover/cover_test.go`
- `internal/io/io_test.go`
- `internal/path/path_test.go`
- `internal/test`: shared test helpers and scenario scaffolding used by the test suites above.

## CI

CircleCI config: `.circleci/config.yml`.

The main build job initializes submodules, then runs:

- `make source-key`
- `make clean`
- `make dep`
- `make clean`
- `make lint`
- `make sec`
- `make specs`
- `make build`
- `make coverage`
- `make codecov-upload`

Artifacts and test results are stored from `test/reports`.

## Conventions

- Prefer wrapped errors with context via `fmt.Errorf("...: %w", err)`.
- Sentinel errors in `internal/cover`: `ErrInvalidMode`, `ErrUnsupportedMode`, `ErrEmptyProfiles`.
- Go files and Makefiles use tabs (`.editorconfig`).
