# Agents rules

## Rules for writing docs

- Use the same heading levels and bullet markers as the surrounding sections
- Do not use em dashes
- Do not use colons or semicolons in prose, code blocks and file paths are exempt
- Use at most two adjectives before a noun
- State each rule once across all AGENTS.md files and point to the owning file instead of restating it
- Do not use "It's not X, it's Y" constructions
- Keep each bullet to one sentence under 25 words

## Code quality

- Keep solutions simple and direct, with no speculative abstractions or unused code
- Follow the existing style and naming of the surrounding package
- Fix root causes and do not silence linters without a short comment explaining why
- Split long functions and nested logic into small helpers with clear names
- Avoid magic constants and share only cross-cutting contracts across services
- Fail fast on invalid configuration and batch or fan-out errors
- Return actionable error details at API boundaries while logging internal causes once
- Keep comments and docs current and remove stale or dead code promptly

## Testing

- Test behavior that matters such as core logic, data and protocol contracts, error handling, and concurrency or boundary conditions
- Do not test trivial code such as getters, constants, struct literals, plain wiring, generated code, or third-party libraries
- Assert on observable results, not internals, so a behavior-preserving refactor does not break tests
- Cover each behavior once and delete duplicate tests instead of adding near-identical cases
- Add a test that fails without the fix for every bug fix
- Keep tests deterministic by injecting clocks, randomness, and I/O and by avoiding sleeps
- Prefer real values over mocks and mock only at process or network boundaries
- Use auto-generated mocks when mocking is required and never hand-roll interface mocks
- Skip unit tests for pure wiring and reconsider abstractions requiring heavy mock setup
- Never weaken or remove an assertion on valid behavior to make a test pass

## Go services

- The Go workspace lives in `system/` with `system/go.work`
- Do not leave unintended edits in `system/go.work.sum`
- `system/go/database` requires `CGO_ENABLED=1` for DuckDB
- On Windows hosts lacking `gcc`, run `database` builds and tests in WSL using `/snap/bin/go`
- Verify changes with `golangci-lint fmt --diff ./...`, `golangci-lint run ./...`, `go generate ./...`, `go vet ./...`, and `go test -race ./...`

## Python inference server

- Located in `system/python/inference-server` and managed with `uv`
- On Windows hosts run `uv` commands in WSL when PyTorch wheels are unavailable natively
- Verify changes with `uv run ruff check .`, `uv run ruff format --check .`, `uv run ty check`, and `uv run pytest`

## MCU firmware

- Located in `mcu/` and built with PlatformIO, with detailed subsystem rules in `mcu/AGENTS.md`
- Follow `mcu/.clang-format` for all C++ changes (4-space indent, 100-column limit, braces on every `if` and loop, no single-line `if`)
- Do not reformat vendored third-party files listed in `mcu/AGENTS.md`
- On Windows hosts run `pio` from `$HOME/.platformio/penv/bin`, `clang-format`, and `clang-tidy` in WSL

## Protobuf contracts

- Source `.proto` files live in `system/proto/`
- Do not hand-edit generated files under `system/proto/gen/`

## Git commits

- Commit one subsystem at a time with `mcu/`, `system/go/`, and `system/python/` in separate commits
- Include only files that belong to the stated change and leave unrelated work unstaged
- Write subjects in imperative mood under 72 characters and describe the outcome rather than the steps
- Prefix subjects with `[<system>]`, using `[go,<service_name>]` for Go services and names such as `python`, `mcu`, or `workflow` elsewhere
- Add a body only when the reason for the change is not clear from the subject
- Run the relevant tests and linters before committing
- Pass `--no-gpg-sign` when committing from non-interactive agent shells where GPG pinentry times out
- Do not amend, rebase, or force push unless the user asks

## Pull requests

- Use stacked diffs for large or multi-subsystem changes so each pull request stays focused and reviewable
- Keep CI checks green and verify generated files match committed outputs before requesting review

## Data preservation

- Treat the system as beta and preserve existing database and monitoring data across changes
- Use backwards-compatible schema migrations and never drop, wipe, or reset deployed storage

## Cross-repo sync

- Update the companion `helm-charts` repository when changing service ports, environment variables, health probes, or alert metrics
- Update `grafana-provisioning-weather-station` when renaming or changing exported Prometheus metrics or DuckDB schemas
