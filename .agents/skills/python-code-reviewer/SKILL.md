---
name: python-code-reviewer
description: >-
  Review Python pull requests, diffs, and modules under
  system/python/inference-server/ against strict typing, exception mapping,
  configuration, concurrency, and testing standards. Use this skill when asked
  to review Python code, audit inference-server, or inspect Python CI checks.
---

# Python Code Reviewer

Use this skill to review changes under `system/python/inference-server/`.

## Prerequisites

- Read `AGENTS.md`, `system/AGENTS.md`, and `system/python/inference-server/AGENTS.md` before reviewing.
- Check pull request metadata, existing comments, and CI logs with `gt pr view`, `gt pr checks`, and `gt run logs`.
- Compute the three-dot diff against the base branch so every inline comment lands on a valid diff line.
- Audit adjacent untouched modules in `inference/` and `tests/` for parity, lifecycle, or config bugs alongside the diff.

## Priority Quality Rubric

- Prioritize configuration clarity, dependency injection seams, and clean server lifecycle above other non-functional concerns.
- Expect strict typing (`ty`, `Protocol`, frozen dataclasses, `Sequence`), small cohesive helpers, and explicit exception hierarchies.
- Flag both high-severity bugs and medium-severity readability, duplication, naming, or stale-doc issues.
- Prefer fail-fast validation and actionable client error details at gRPC boundaries.

## Error Mapping and Protobuf Boundary Checklist

- Check that each gRPC handler uses one top-level `try` block so unexpected validation or formatting errors never escape as `UNKNOWN`.
- Flag dead `except` clauses inside split `try` blocks and missing `context.is_active()` checks before heavy CPU inference.
- Check that internal error logs include RPC name, `node_id`, and horizon while preserving actionable client error details.
- Check protobuf `Timestamp` validation for all four edges (`HasField`, lower and upper second bounds, `nanos` in `0..999_999_999`, and horizon plus midpoint overflow).
- Check that observation validation errors include the offending index.

## Configuration, DI, and Lifecycle Checklist

- Check that `Config` validates all numeric and string bounds in `__post_init__`.
- Flag boolean environment parsers that silently evaluate typos to `False` and numeric parsers that omit the variable name on failure.
- Flag defaults duplicated between class definitions and `from_env()` or manual field copying instead of `dataclasses.replace`.
- Flag module-import side effects such as top-level `logging.basicConfig` and unsafe signal handlers calling logging or `sys.exit`.
- Check that `add_insecure_port` is verified non-zero, `bound_port` is logged, background threads are guarded and joined in `stop()`, and `main()` exposes a DI seam.
- Check that idle model eviction uses an injectable `time.monotonic` clock and never unloads a pipeline during active `predict()` execution.
- Check that metadata methods such as `max_recommended_horizon()` stay lazy-safe and never trigger hidden model downloads or loads.

## Data Parity, Numerical Safety, and Testing Checklist

- Compare validator and feature-extraction paths to ensure sorting, bucketing (`//` vs `round`), deduplication, and outage trimming cannot diverge.
- Flag `NaN` or `inf` quantile propagation into protobuf outputs, unsorted quantile levels, and silent forecast horizon truncation.
- Flag long or duplicated RPC handlers, duplicated sensor bounds or magic constants, unused functions, stale `README.md` notes, and cross-module imports of `_`-prefixed helpers.
- Verify strict typing (`Sequence` params, `tuple` fields in frozen dataclasses, parameterized `ForecastBackend` or `Protocol`).
- Check tests for `pytest.raises(..., match=...)`, `@pytest.mark.parametrize`, `pytest.approx`, shared fixtures in `tests/conftest.py`, and full hourly plus daily coverage.
- Flag tests that monkeypatch internal helpers or reach into private attributes instead of using injected clocks or factories.

## Verification and Posting Review

- Verify changes with `uv run ruff check .`, `uv run ruff format --check .`, `uv run ty check`, and `uv run pytest`.
- Post inline comments on exact diff lines plus one structured summary covering blockers, diff findings, and adjacent audit improvements.
- Preview the Gitea review payload with `gt pr review <id> --comment --body-file <summary> --comments-file <inline.json> --dry-run --yes` before submitting.
