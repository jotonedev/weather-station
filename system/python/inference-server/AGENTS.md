# Python agents rules

This file extends the root `AGENTS.md` with rules specific to `system/python/inference-server/`.

## Architecture and error handling

- Keep functions small and cohesive and split shared RPC orchestration into helper functions
- Define explicit exception hierarchies and map them to gRPC codes in one top-level `try` block per RPC
- Include request context such as `node_id` and RPC name when logging internal failures
- Validate protobuf `Timestamp` presence, second bounds, `nanos` range, and horizon overflow together
- Share one history normalization path between validation and feature extraction so bucketing cannot diverge

## Configuration and lifecycle

- Validate `Config` bounds in `__post_init__`, reject invalid boolean strings, and name the offending variable on parse errors
- Configure logging inside `main` instead of at module import time and apply CLI overrides with `dataclasses.replace`
- Keep signal handlers minimal by setting a shutdown event instead of logging or calling `sys.exit`
- Check `add_insecure_port` for zero, join background threads on stop, and guard model eviction against active inference
- Keep metadata methods lazy-safe and use `time.monotonic` with an injectable clock for timeouts

## Testing

- Write tests with plain `pytest` functions, not test classes, and put shared fixtures in `tests/conftest.py`
- Use `pytest.mark.parametrize` for input variations of one behavior instead of copying test functions
- Use `pytest.raises` with `match` to assert the specific error and message
- Use `monkeypatch` for environment and attributes, and avoid patching private functions of the code under test
- Do not load real models in unit tests, use the backend interface with a stub
- Use `pytest.approx` with explicit tolerances for scalars and `numpy.testing` assertions for arrays

## Typing and linting

- Annotate public functions so `uv run ty check` passes without new ignores
- Use `Sequence` for read-only parameters, tuples in frozen dataclasses, and `Protocol` or parameterized generics for backend contracts
- Promote helpers shared across modules or tests to public names instead of importing underscore-prefixed symbols
- Do not add `# noqa` or `# type: ignore` without a short reason
