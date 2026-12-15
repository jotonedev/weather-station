# MCU agents rules

This file extends the root `AGENTS.md` with rules specific to `mcu/`.

## Build and test boundaries

- Verify changes in `mcu/` with `pio test -e native` and `pio run -e control-node -e base-station -e as5600-test`
- All PlatformIO environments compile with `-std=gnu++23`
- Never upload firmware (`-t upload`) or open a serial monitor unless the user explicitly asks

## Formatting and linting

- Follow formatting rules in the root `AGENTS.md` and exclude vendored libraries shown in this command

  ```sh
  find src lib test -type f \( -name '*.cpp' -o -name '*.h' \) \
    ! -path 'lib/CC1101/*' ! -path 'lib/AS5600/src/AS5600.*' \
    ! -path 'lib/Aht20/src/Adafruit_AHTX0.*' ! -path 'lib/Bmp180/src/Adafruit_BMP085.*' \
    ! -path 'lib/Pms7003/src/PMS.*' \
    -exec clang-format --dry-run --Werror {} +
  ```

- Run `clang-tidy` from `mcu/` against `mcu/.clang-tidy` using the source discovery in `.github/workflows/mcu.yml` with `-std=gnu++23`
- If `clang-format` or `clang-tidy` is missing locally, follow `mcu/.clang-format` manually and report that the check did not run

## Library portability and protocol

- Organize sensor code as per-instrument libraries under `lib/` and share `lib/AS5600/` across rotary instruments
- Vendor third-party libraries needing fixes into `lib/<Name>/` with their upstream `LICENSE` file and patch in place
- Keep node `main.cpp` files under roughly 200 lines by extracting focused support files
- Keep pure library logic free of Arduino headers and wrap hardware code in `#ifdef ARDUINO` for `[env:native]`
- Keep FreeRTOS guards in `lib/Sync/src/Sync.h` header-only and unused by native libraries or tests
- `lib/CC1101` and `lib/RadioAdapter` are ignored under `[env:native]`
- Changes to `WeatherData` or packet encoding in `lib/Weather/` affect both `control-node` and `base-station`
- Keep CC1101 FEC, whitening, CRC, and fixed-length frames enabled for reliable 433 MHz links
- Use `#ifndef` include guards consistently across all MCU headers
- Wire every constant in `constants.h` or `config.h` into constructors instead of duplicating library defaults
- Preserve monotonic ARQ sequence counters across radio re-initialization and check `poll` and `enterRxMode` return statuses
- Keep RTC-persisted structs free of implicit padding bytes before computing CRC32 checksums

## Testing

- Follow general testing rules in the root `AGENTS.md`
- Keep native tests to one `test_<lib>.cpp` unit suite per library under `test/` without cross-library suites
- Prioritize packet encoding round trips, ARQ retries, sequence wraparound, and Outbox and Ingest boundaries
- Inject radio behavior through library interfaces alongside time injection rules from the root `AGENTS.md`

## Hardware, concurrency, and secrets

- Do not assign ESP32-S3 reserved pins listed in `src/control-node/constants.h`
- Power all AS5600 sensors from `3.3V` with `DIR` tied to `GND` so I2C stays ESP32-S3 safe
- Guard every access to shared `Wire` between `SensorPollTask` and `loop()` with `wireMutex`
- Release `wireMutex` before sensor conversion waits so AHT20 and BMP180 delays never starve the anemometer task
- Guard FreeRTOS critical sections and mutexes with `CriticalSection` and `MutexGuard` from `lib/Sync/src/Sync.h`
- Use `std::atomic` instead of `volatile` for cross-core shared flags and heartbeat timestamps
- Keep `CriticalSection` scopes to tiny copies and never run CRC32 or floating-point loops inside them
- Always check `MutexGuard::locked()`, `xSemaphoreCreateMutex()`, task creation, `Preferences::begin()`, and `HTTPClient::begin()` return values
- Expose atomic `snapshotAndReset` methods on concurrent sensors instead of acquiring spinlocks across multiple getters
- Pair timestamps and sequence baselines with explicit `bool` flags instead of using zero as an unset sentinel
- Saturate narrow retry counters to prevent wraparound during extended outages
- Never call `Preferences`, I2C, mutexes, `delay`, or `Serial` inside `CriticalSection`, and keep instrument logic pure
- Keep FreeRTOS tasks and `loop()` non-blocking so task heartbeats reset the watchdog within `WATCHDOG_TIMEOUT_MS`
- Keep `I2C_CLOCK_HZ` at 100 kHz in `src/control-node/constants.h` for signal integrity over 1 m cables
- Keep active anemometer polling in `SensorPollTask` at 10 ms and slow polling only during sustained standstill
- Keep `loop()` idle pacing on Core 1 so Core 0 `SensorPollTask` runs unaffected
- Use `WIFI_PS_MIN_MODEM` on `base-station` and never enable full WiFi disconnect or duty-cycling
- Do not rely on deep sleep or bare-module power changes on `control-node`
- Keep `control-node` on hybrid `espidf, arduino` with tickless light sleep pending bench verification
- Never commit real WiFi or ingest credentials in `src/base-station/config.h` and keep `CALIBRATION_MODE=0` in `[env:control-node]`
