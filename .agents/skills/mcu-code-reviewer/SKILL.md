---
name: mcu-code-reviewer
description: >-
  Review ESP32-S3 and C++23 firmware pull requests, diffs, and libraries under
  mcu/ against concurrency, wraparound, configuration, clang-tidy, and
  complexity standards. Use this skill when asked to review MCU code, audit
  mcu/src or mcu/lib, or inspect MCU CI failures.
---

# MCU Code Reviewer

Use this skill to review changes under `mcu/` and `.github/workflows/mcu.yml`.

## Prerequisites

- Read `AGENTS.md` and `mcu/AGENTS.md` before reviewing and never request edits to vendored third-party files listed in `mcu/AGENTS.md`.
- Check pull request metadata, existing comments, and failed CI logs with `gt pr view`, `gt pr checks`, and `gt run logs`.
- Compute the three-dot diff against the base branch so every inline comment lands on a valid diff line.
- Audit adjacent untouched code in `mcu/src/` and `mcu/lib/` for cross-node protocol, concurrency, or config issues alongside the diff.

## Priority Quality Rubric

- Prioritize configuration and initialization clarity above other non-functional concerns.
- Target long nested functions, unclear naming, stale docs, duplicated logic, magic constants, boilerplate, and implicit state or lifecycle ordering.
- Flag both high-severity firmware bugs and medium-severity readability, maintainability, or test-coverage issues.

## Concurrency, Timing, and Wraparound Checklist

- Flag `volatile` used for cross-core flags or timestamps instead of `std::atomic` with explicit memory ordering.
- Check `CriticalSection` blocks so they perform only tiny copies and never run CRC32, floating-point loops, I2C, `Preferences`, `delay`, or `Serial`.
- Verify every `MutexGuard::locked()`, `xSemaphoreCreateMutex()`, task creation, `Preferences::begin()`, and `HTTPClient::begin()` return value is checked.
- Flag multi-call spinlock reads followed by `resetStats()` (TOCTOU windows) and recommend a single atomic `snapshotAndReset()` method.
- Flag zero-value sentinels for `millis()`, `micros()`, or sequence numbers instead of an explicit `bool` flag.
- Check narrow counters such as `uint8_t` retry indices and `uint16_t` sequence deltas for silent wraparound or boundary bugs (`0`, `0x7FFF`, `0x8000`, `0xFFFF`).
- Verify cooperative sensor pollers enforce a starvation bound (`isOverdueBy`) below `WATCHDOG_TIMEOUT_MS` with a `static_assert` guard.
- Check that bus-recovery gates use fresh poll results or force immediate diagnostic retries on invalid status reads instead of cached status.
- Keep `uint32_t` threshold comparisons unsigned after signed wraparound subtraction rather than casting thresholds to `int32_t`.

## Radio, Persistence, and Configuration Checklist

- Check cross-node interactions between `control-node` and `base-station` when changing `WeatherData`, `ARQ`, `TxLink`, or `SequenceGap`.
- Verify radio re-initialization preserves monotonic `currentTxSeq` and callers check `ARQ::poll()` and `enterRxMode()` return statuses rather than inferring success from `RadioState::IDLE`.
- Check structs stored in `RTC_NOINIT_ATTR` and hashed with `esp_rom_crc32_le` for uninitialized implicit padding bytes.
- Verify every constant in `constants.h` and `config.h` is actually wired into constructors rather than shadowed by duplicated library defaults.
- Check that dependencies are passed by reference when non-null rather than nullable raw pointers with unchecked dereferences.
- Flag large stack allocations such as `WiFiClientSecure` on disabled branches and hand-rolled JSON `snprintf` buffers outside `lib/Ingest/`.

## Style, Build, and Testing Checklist

- Check `mcu/.clang-format` compliance, `#ifndef` include guards across headers, and `clang-tidy` rules such as `modernize-use-auto` on casts.
- Document `NOLINT(misc-const-correctness)` when newer `clang-tidy` flags `T*` arguments passed by reference to `std::atomic<T*>::compare_exchange_strong`.
- Flag node `main.cpp` files exceeding roughly 200 lines, duplicated radio initialization, and copy-pasted logic in assembly test sketches.
- Verify `.github/workflows/mcu.yml` builds every firmware environment listed in `mcu/AGENTS.md`.
- Check native unit tests in `mcu/test/test_<lib>.cpp` for real boundary coverage, unused includes, misnamed duplicate tests, and injected clocks or radios without real sleeps.

## Verification and Posting Review

- Verify MCU changes in WSL using `pio test -e native`, `clang-format`, `clang-tidy`, and the PlatformIO build environments listed in `mcu/AGENTS.md`.
- Post inline comments on exact diff lines plus one structured summary covering blockers, diff findings, and adjacent audit improvements.
- Preview the Gitea review payload with `gt pr review <id> --comment --body-file <summary> --comments-file <inline.json> --dry-run --yes` before submitting.
