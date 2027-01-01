#ifndef CONSTANTS_H
#define CONSTANTS_H

// =============================================================================
// ESP32-S3 Dev board Pin Assignment
// Avoids:
//   - Flash / PSRAM bus: GPIO 26–37 (strictly reserved on ESP32-S3)
//   - Native USB (D- / D+): GPIO 19, 20
//   - Strapping pins: GPIO 0, 3, 45, 46
//   - Hardware UART0 console: GPIO 43, 44
//   - Onboard RGB LED: GPIO 38 / 48
// =============================================================================

// --- CC1101 Radio SPI ---
#define RADIO_CS_PIN 10
#define MOSI_PIN 11
#define SCK_PIN 12
#define MISO_PIN 13
#define RADIO_GDO0_PIN 14

// --- I2C Bus 1 (Hardware Wire) ---
// Dedicated: Anemometer AS5600 (@ 0x36)
// All AS5600 DIR pins are tied to GND in hardware.
#define ANEMOMETER_SDA_PIN 42
#define ANEMOMETER_SCL_PIN 2

// --- I2C Bus 2 (Hardware Wire1) ---
// Dedicated: Rain Meter AS5600 (@ 0x36)
#define RAIN_METER_SDA_PIN 8
#define RAIN_METER_SCL_PIN 9

// Funnel radius r = 55 mm -> Area A = π * r² = 9503.3178 mm²
// Bucket volume V = 7.125 ml = 7,125 mm³ (avg of 8, 7, 7, 7, 7, 6, 8, 7 ml)
// Rainfall depth per tip = V / A = 7,125 / (π * 55²) ≈ 0.749738 mm
#define RAIN_METER_FUNNEL_RADIUS_MM 55.0f
#define RAIN_METER_BUCKET_VOLUME_ML 7.125f
#define RAIN_METER_CALIBRATION_MM_PER_TIP                                                          \
    ((RAIN_METER_BUCKET_VOLUME_ML * 1000.0f) /                                                     \
     (3.14159265f * RAIN_METER_FUNNEL_RADIUS_MM * RAIN_METER_FUNNEL_RADIUS_MM))

// --- I2C Bus 3 (Software I2C / SoftWire) ---
// Dedicated: Wind Vane AS5600 (@ 0x36)
// Single calibration offset applied on the control node after software CCW inversion
// (base station and data-ingest offsets are 0).
#define WIND_VANE_SDA_PIN 41
#define WIND_VANE_SCL_PIN 40
#define WIND_VANE_CALIBRATION_OFFSET 256.5f

// --- I2C Bus 4 (Software I2C / SoftWire) ---
// Dedicated: Environmental AHT20 (@ 0x38) + BMP180 (@ 0x77)
#define ENV_I2C_SDA_PIN 4
#define ENV_I2C_SCL_PIN 5

// --- Calibration settings ---
// Set to 1 to disable radio transmissions and stream telemetry to Serial.
// Set to 0 for normal production operation.
#ifndef CALIBRATION_MODE
#define CALIBRATION_MODE 0
#endif

// Enable verbose UART0 Serial diagnostics (defaults to CALIBRATION_MODE).
#ifndef DEBUG_SERIAL
#define DEBUG_SERIAL CALIBRATION_MODE
#endif

// Speed factor for anemometer: m/s per RPM
#define ANEMOMETER_SPEED_FACTOR 0.032f

// --- PMS7003 Particulate Matter Sensor (UART2) ---
#define PMS_RX_PIN 17
#define PMS_TX_PIN 18

// =============================================================================
// Reporting and link policy
// =============================================================================

// How often a reading is sampled and scheduled for the radio link.
#ifndef REPORT_INTERVAL_MS
#define REPORT_INTERVAL_MS 180000uL
#endif
// ACK wait before ARQ retransmits (2.4 kBaud airtime RTT ~507 ms, ACK wait ~130 ms).
#define TX_ACK_TIMEOUT_MS 600uL
// CC1101 TX output power in dBm (valid 433 MHz steps: -30, -20, -15, -10, 0, 5, 7, 10).
#define RADIO_TX_POWER_DBM 7
// Attempts per reading before it is dropped.
#define TX_MAX_ATTEMPTS 3
// Delay before retrying a busy or failed send attempt.
#define TX_BACKOFF_MS 2000uL
// Upper bound for one attempt to settle, forces a radio re-sync when exceeded.
#define TX_HARD_TIMEOUT_MS 12000uL
// Consecutive dropped readings before the radio is initialized again.
#define RADIO_REINIT_THRESHOLD 3
// The board restarts when the loop stalls this long.
#define WATCHDOG_TIMEOUT_MS 10000uL
// Hardware and software I2C transaction timeout to recover from bus glitches.
#define I2C_TIMEOUT_MS 20u
#define I2C_CLOCK_HZ 100000uL
#define I2C_RECOVERY_FAIL_THRESHOLD 3u
#define I2C_RECOVERY_COOLDOWN_MS 10000uL

// AHT20 operating bounds and jump-guard thresholds (soft reset + re-read on spike).
#define AHT20_MIN_VALID_TEMP_C (-20.0f)
#define AHT20_MAX_VALID_TEMP_C 50.0f
#define AHT20_MAX_TEMP_JUMP_C 5.0f
#define AHT20_MAX_TEMP_RATE_C_PER_MIN 1.5f
#define AHT20_JUMP_WINDOW_MS 1800000uL
#define AHT20_STEP_CONFIRM_TOLERANCE_C 2.0f

// PMS7003 duty-cycling policy: wake for 30s every 30 minutes (60 min backoff on timeout).
#define PMS_BAUD_RATE 9600uL
#define PMS_SAMPLE_INTERVAL_MS 1800000uL
#define PMS_WARMUP_MS 30000uL
#define PMS_READ_TIMEOUT_MS 10000uL
#define PMS_REPORT_EXPIRY_MS 1800000uL
#define PMS_SLEEP_RETRY_MS 5000uL
#define PMS_DISCONNECTED_RETRY_MS 3600000uL
#define PMS_HUMIDITY_STOP_PCT 92.0f
#define PMS_HUMIDITY_RESUME_PCT 88.0f
#define PMS_HUMIDITY_RESUME_READINGS 5u
#define PMS_SAMPLE_FRAMES 5u

// AS5600 dynamic polling and diagnostic cadence policy.
#define AS5600_DIAG_INTERVAL_MS 180000uL
#define ANEMOMETER_ACTIVE_PERIOD_MS 10uL
#define ANEMOMETER_STANDSTILL_PERIOD_MS 160uL
#define RAIN_METER_ACTIVE_PERIOD_MS 30uL
#define RAIN_METER_REST_PERIOD_MS 640uL
#define WIND_VANE_ACTIVE_PERIOD_MS 3000uL
#define WIND_VANE_STANDSTILL_PERIOD_MS 60000uL
#define WIND_VANE_WATCHDOG_TIMEOUT_MS 75000uL
#define SENSOR_POLLER_MAX_OVERDUE_MS 1000uL

// NVS keys for the boot counter and last failure tag.
#define NVS_NAMESPACE "control"
#define NVS_KEY_BOOTS "boots"
#define NVS_KEY_LAST_ERR "lasterr"
// Boots in a row without a successful send flag a crash loop.
#define BOOT_CRASH_THRESHOLD 4

#endif // CONSTANTS_H