---
name: go-code-reviewer
description: >-
  Review Go pull requests, diffs, and services under system/go/ against the
  repository's Uber fx, error handling, testing, and complexity standards. Use
  this skill when asked to review Go code, audit Go services, or inspect Go CI
  failures in weather-station.
---

# Go Code Reviewer

Use this skill to review changes under `system/go/` and `.github/workflows/go-test.yml`.

## Prerequisites

- Read `AGENTS.md`, `system/AGENTS.md`, and `system/go/AGENTS.md` before reviewing.
- Check pull request metadata, existing comments, and failed CI logs with `gt pr view`, `gt pr checks`, and `gt run logs`.
- Compute the three-dot diff against the base branch so every inline comment lands on a valid diff line.
- Audit adjacent untouched code in touched services for systemic complexity or DI issues alongside the diff.

## Priority Quality Rubric

- Prioritize configuration clarity and Uber fx dependency injection above other non-functional concerns.
- Keep the uniform `handler`, `controller`, and `gateway` or `repository` layer structure across all Go services.
- Keep `system/go/common` limited to true cross-cutting contracts or transport primitives while leaving service boilerplate local.
- Flag both high-severity bugs and medium-severity readability, naming, duplication, or complexity issues.
- Expect stacked diffs for large or multi-subsystem pull requests.

## Configuration and Uber fx Checklist

- Check that every `NewConfig` returns `(Config, error)` by value and fails fast on invalid values.
- Flag `optional:"true"` fields in `fx.In` structs used only for injecting test mocks instead of `fx.As` or package-private test constructors.
- Flag filesystem, network, or database I/O inside `New*` constructors instead of `fx.Hook.OnStart`.
- Verify `fx.Hook.OnStop` waits for background goroutines and honors `ctx` during gRPC `GracefulStop`.
- Flag empty `fx.Module` placeholders, unused constructor parameters, stale comments, and `http.Client` instances lacking a timeout.

## Error Contract and Boundary Checklist

- Check that shared domain errors return `weather-station/common/errs` sentinels directly without pass-through controller aliases.
- Check that unexpected internal errors use `fmt.Errorf` with `%w` rather than `errs.Wrap(errs.CodeInternal, ...)` so `context.DeadlineExceeded` and `context.Canceled` stay distinct.
- Check that custom error types preserve `Cause` in `Error()` so `zap.Error` and `%w` chains never lose root causes.
- Check that gRPC interceptors pass through existing `status.Error` values such as `grpc/health` `NotFound` without rewriting them to `Internal`.
- Check that HTTP and gRPC boundaries preserve actionable client error detail such as failing batch indices while logging internal causes once.
- Check that gRPC client gateways translate upstream gRPC status codes back into `errs` instead of flattening them to HTTP 500.
- Check that batch and fan-out loops validate inputs up front and fail fast on the first error without double-logging.

## Complexity, Concurrency, and Testing Checklist

- Flag functions with excessive length, deep nesting, mixed responsibilities, magic constants, or implicit cross-call state.
- Check `/metrics` handlers for unsynchronized `GaugeVec.Reset()` or `Set()` races under concurrent Prometheus scrapes.
- Flag exported mutable globals such as package-level slices and dead exported helpers with zero production callers.
- Verify mocks exist only at I/O or process boundaries using generated `gomock` mocks with zero hand-rolled mocks.
- Check that `gomock.NewController` runs inside each `t.Run` subtest rather than during outer test table construction.
- Flag duplicate tests of embedded or shared helpers, pure wiring tests, custom lifecycle fakes instead of `fxtest.NewLifecycle`, and `time.Sleep` polling.
- Verify CI drift checks cover every Go module, catch untracked generated files, and run without prior steps dirtying `go.mod` or `go.sum`.

## Verification and Posting Review

- Verify Go changes with `gofmt`, `go vet ./...`, and `go test -race ./...` and run `system/go/database` checks in WSL via `/snap/bin/go`.
- Post inline comments on exact diff lines plus one structured summary covering blockers, diff findings, and adjacent audit improvements.
- Preview the Gitea review payload with `gt pr review <id> --comment --body-file <summary> --comments-file <inline.json> --dry-run --yes` before submitting.
