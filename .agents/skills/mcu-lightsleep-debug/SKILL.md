---
name: mcu-lightsleep-debug
description: >-
  Debug ESP32-S3 automatic light-sleep, power-lock, watchdog, and wakeup issues
  on weather-station MCU boards using esp_pm_dump_locks dumps, exception backtraces,
  and a hardware UART0 connection. Use when light sleep fails to enter, standby
  current is too high, tasks stall during sleep, or inspecting [Diag] and PM lock dumps.
---

# ESP32-S3 Light-Sleep Debugging (Dumps & UART)

Use this skill to diagnose automatic light-sleep (`CONFIG_FREERTOS_USE_TICKLESS_IDLE=y`) issues on `control-node` and `base-station` under `mcu/`.

## 1. Connect via Hardware UART0 (Avoid USB-Serial-JTAG Interference)

Native USB-Serial-JTAG on ESP32-S3 affects both sleep entry and where logs are routed:

- **`base-station` (`lolin_s3_mini`)**:
  - `sdkconfig.defaults.base-station` sets `CONFIG_USJ_NO_AUTO_LS_ON_CONNECTION=y`, which intentionally blocks automatic light sleep whenever a USB host is connected (`usb=1` in `[Diag]`, triggered by host SOF frames even without an open terminal; a dumb USB power brick leaves `usb=0`).
  - `mcu/platformio.ini` sets `-DARDUINO_USB_CDC_ON_BOOT=1`, which routes Arduino `Serial` (`[Diag]`, `BootWatchdog` logs, and `[ERROR]`/`[WARN]`/`[OK]` messages) to USB CDC, while `esp_pm_dump_locks(stdout)` and ESP-IDF/ROM panics go to hardware UART0 (`GPIO 43` TX, `GPIO 44` RX) via `CONFIG_ESP_CONSOLE_UART_DEFAULT=y`.
  - To observe real light sleep with full logs on UART0, power the board externally (leaving native USB unplugged), connect a 3.3 V USB-UART adapter to UART0 (`GPIO 43`/`44`, `GND`), and temporarily replace `-DARDUINO_USB_CDC_ON_BOOT=1` with `-DARDUINO_USB_CDC_ON_BOOT=0` in `[env:base-station]` so `Serial` also prints on UART0.
- **`control-node` (`esp32-s3-devkitc-1`)**:
  - `sdkconfig.defaults.control-node` sets `CONFIG_ESP_CONSOLE_SECONDARY_NONE=y`, and in production (`!DEBUG_SERIAL && !CALIBRATION_MODE`) `mcu/src/control-node/main.cpp` clears the `USB_SERIAL_JTAG` pad/pullup registers 5 s after boot. Monitor hardware **UART0** (`GPIO 43` TX, `GPIO 44` RX) at `115200` baud.

Attach PlatformIO's monitor with `-e` matching the target board so `esp32_exception_decoder` uses the right ELF:

```bash
cd mcu
pio device monitor -e <control-node|base-station> -p <UART_PORT> -b 115200 --filter esp32_exception_decoder --filter time
```

> Do not upload firmware or open a serial monitor autonomously unless the user asks (`mcu/AGENTS.md`).

## 2. Enable Diagnostic and PM Lock Dumps

Both environments enable `CONFIG_PM_ENABLE=y` and `CONFIG_PM_PROFILING=y` in `sdkconfig.defaults.*`, which activates `esp_pm_dump_locks(stdout)` and sleep-time accounting.

- **`control-node` (`10 s` cadence)**: Production builds set `-DDEBUG_SERIAL=0`, compiling out `pollDiagnostics()` (`mcu/src/control-node/node_telemetry.cpp`). Build a diagnostic image with `PLATFORMIO_BUILD_UNFLAGS="-DDEBUG_SERIAL=0" PLATFORMIO_BUILD_FLAGS="-DDEBUG_SERIAL=1"` (or temporarily edit `mcu/platformio.ini`) to print `[Diag]` and `esp_pm_dump_locks(stdout)` every 10 s.
  - Note: `DEBUG_SERIAL=1` also disables the 5 s `USB_SERIAL_JTAG` PHY shutdown in `mcu/src/control-node/main.cpp` (~1.8 mA extra current), so do not use a `DEBUG_SERIAL=1` build for final standby-current measurements.
- **`base-station` (`60 s` cadence)**: `mcu/src/base-station/boot_watchdog.cpp` prints `[Diag]` every 60 s and calls `dumpPowerLocksIfUsbConnected()` (`mcu/src/base-station/power_management.cpp`), which only calls `esp_pm_dump_locks(stdout)` when `usb_serial_jtag_is_connected()` is true. To dump PM locks over UART0 while native USB is unplugged, temporarily call `esp_pm_dump_locks(stdout)` plus `fflush(stdout)` unconditionally inside `dumpPowerLocksIfUsbConnected()`.

## 3. Interpret `[Diag]`, Boot Errors, and `esp_pm_dump_locks`

### Boot errors and `[Diag]` fields

- **Boot error tag (`lasterr`)**: Not printed in `[Diag]`. `BootWatchdog::loadBootCounter()` (`mcu/lib/BootWatchdog/src/BootWatchdog.cpp`) reads `NVS_KEY_LAST_ERR` once during `setup()`, logs `[WARN] Previous last error: <tag>` to `Serial`, and deletes it. Common `storeLastError` tags include `pm_config`, `gpio_wake`, `anemo_wdt`, `vane_wdt`, `rain_wdt`, `poller_wdt`, `sender_wdt`, `ntp_wdt`, `wire_mutex`, `nvs_mutex`, `outbox_mutex`, `task_start`, `radio_init`, `radio_reinit`, and `radio_rx`.
- **`control-node` `[Diag]`**: Reports `up`, `boots`, `txok`, `txdrop`, `resyncs`, `state`, `rssi`, and sensor readiness (`anemo`, `vane`, `rain`, `aht`, `bmp`, `pmsState`). PM initialization failure sets `kHealthFlagPmFault` (`0x40` in `health.flags`, visible on `base-station` as `[Diag] node flags=0x..`) and logs `[ERROR] Power management config failed: %d` or `[ERROR] PM no-light-sleep lock create failed: %d`.
- **`base-station` `[Diag]`**: Reports `pmOk=0` if `esp_pm_configure()` or `esp_pm_lock_create()` failed, `usb=1` when native USB host SOF frames keep sleep inhibited, and `marc=0x%02X` for CC1101 state.

### Reading `esp_pm_dump_locks(stdout)`

Each row reports lock `name`, type (`CPU_FREQ_MAX`, `APB_FREQ_MAX`, `NO_LIGHT_SLEEP`), active reference `count`, and cumulative active time/percentage. At the bottom, `Sleep time` shows actual time spent in light sleep.

#### `Sleep time` is `0%` and a lock shows nonzero `count` or high active time

- **`rmt` / `ESP_PM_CPU_FREQ_MAX` held**: `rgbLedWrite()` leaves the RMT TX channel active. Verify `rmtDeinit(rgbPin)` ran during `setup()` (`mcu/src/control-node/main.cpp`).
- **`active_io` (`ESP_PM_NO_LIGHT_SLEEP`) held**:
  - On `control-node`, check `setLightSleepInhibited(...)` in `mcu/src/control-node/main.cpp` (`txLink.hasPending()`, `txLink.phase() == Transmitting`, `pms.state() == Reading`).
  - On `base-station`, check `LightSleepGuard` scopes around `arq.poll()`, `initRadioAndListen()`, `arq.startReceiveData()`, and `arq.getRadioMarcstate()`. Inside `ARQ`/`CC1101`, `radio.transmit()` and `readData()` have `5000 ms` timeouts (`mcu/lib/CC1101/src/cc1101.cpp`) that hold `active_io` if SPI stalls.
- **`usj` / `usb_serial_jtag` lock**: Native USB cable is connected to a host on `base-station` (`CONFIG_USJ_NO_AUTO_LS_ON_CONNECTION=y`); switch to UART0 only.
- **`wifi` / `esp_wifi` lock**: Wi-Fi is associating (`ensureWifi()` waits up to `WIFI_CONNECT_TIMEOUT_MS` = `15000 ms`), transmitting, or missing `WiFi.setSleep(WIFI_PS_MIN_MODEM)` / `CONFIG_ESP_WIFI_STA_DISCONNECTED_PM_ENABLE=y`.

#### No PM lock is held (`count=0`), but `Sleep time` stays near `0%`

- **Idle window shorter than threshold**: `CONFIG_FREERTOS_IDLE_TIME_BEFORE_SLEEP=3` ticks (`3 ms` at `CONFIG_FREERTOS_HZ=1000`). Check for tasks waking every `<= 3 ms` or falling through to `vTaskDelay(10)` (`control-node/main.cpp` in `CALIBRATION_MODE=1` or `RetryDelay`/`Dropped` phases; `SensorPollTask` in `sensor_poller.cpp` uses `10 ms` active polling during wind and `alignToIdleGrid` at `160 ms` standstill).
- **GPIO wakeup level stuck active (`StuckHigh`)**: On `base-station`, if CC1101 `RADIO_GDO0_PIN` (`GPIO 18`) stays `HIGH`, `GPIO_INTR_HIGH_LEVEL` immediately wakes the CPU (`armRadioGdo0Wakeup()` disables wakeup and yields `50 ms` on `StuckHigh`; inspect `marc=0x..` in `[Diag]`).

#### High standby current during sleep or spurious wakeups

- **Floating I2C or WS2812 pins**: Verify `enableI2cSleepPullups()` (`mcu/src/control-node/SoftTwoWire.h`) configures `GPIO_PULLUP_ONLY` on `Wire` (`42`/`2`), `Wire1` (`8`/`9`), and `SoftWire` (`41`/`40`), and that `main.cpp` configures `GPIO_PULLDOWN_ONLY` + `gpio_hold_en()` on the WS2812 pin. If `recoverWireBus()` (`mcu/src/control-node/sensor_sampler.cpp`) restarts `Wire`, ensure sleep pull-ups are re-applied if pins lose hold/pull state.

#### Resets, dropped bytes, or WDT trips during sleep

- **UART2 (`PMS7003`) byte loss**: Light sleep gates APB/UART clocks; ensure `ESP_PM_NO_LIGHT_SLEEP` remains held while `pms.state() == PmsState::Reading`.
- **Watchdog reset while sleeping**:
  - `control-node` (`CONFIG_ESP_TASK_WDT_TIMEOUT_S=10`): `sleepWithWatchdog()` (`mcu/src/control-node/boot_watchdog.cpp`) caps waits to `WATCHDOG_TIMEOUT_MS / 2` (`5 s`), and `SensorPollTask` is also subscribed to TWDT.
  - `base-station` (`CONFIG_ESP_TASK_WDT_TIMEOUT_S=30`): `waitForRadioWakeup()` (`mcu/src/base-station/power_management.cpp`) uses a `5000 ms` `ulTaskNotifyTake` slice, while Core 0 `NtpSync` and `OutboxSender` tasks slice delays via `delayWithHeartbeat(..., 5000uL)` and `FLUSH_IDLE_DELAY_MS` (`10000 ms`).
- **PMS7003 stays `Sleeping` for 30 min after reboot**: Expected after `ESP_RST_TASK_WDT`/`ESP_RST_INT_WDT`/`ESP_RST_WDT` or `bootCount >= 2` (`pms.begin(millis(), deferPmsWake)` in `mcu/src/control-node/main.cpp`) to prevent battery/fan drain during crash loops.
- **Poller starvation & I2C recovery**: `SensorPollTask` enforces `SENSOR_POLLER_MAX_OVERDUE_MS` (1 s) for `RainMeter`/`WindVane` and gates `recoverWireBus()`/`recoverRainBus()` behind `RecoveryGate` (`I2C_RECOVERY_FAIL_THRESHOLD`, `I2C_RECOVERY_COOLDOWN_MS`).
- **Panic / Guru Meditation over UART0**: Capture the full `Backtrace: 0x...` line on UART0 with `esp32_exception_decoder` (native USB CDC drops characters across sleep and reset).

## 4. Cleanup Before Committing

- Revert any temporary `-DDEBUG_SERIAL=1`, `-DARDUINO_USB_CDC_ON_BOOT=0`, or unconditional `esp_pm_dump_locks` edits unless intended.
- Verify `pio test -e native` and `pio run -e control-node -e base-station -e as5600-test` pass before finishing.
