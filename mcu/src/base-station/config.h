#ifndef BASE_CONFIG_H
#define BASE_CONFIG_H

#if __has_include("secrets.h")
#include "secrets.h"
#endif

// =============================================================================
// Networking
// =============================================================================

// WiFi credentials. Override in gitignored src/base-station/secrets.h before flashing.
#ifndef WIFI_SSID
#define WIFI_SSID "your-ssid"
#endif
#ifndef WIFI_PASSWORD
#define WIFI_PASSWORD "your-password"
#endif

// Base ingest host. Both the readings endpoint and the status heartbeat
// live on this host and port. Use http for a local dev server, https for the
// cluster ingress endpoint. Override in gitignored src/base-station/secrets.h
// before flashing.
#ifndef INGEST_BASE_URL
#define INGEST_BASE_URL "https://ingest.example.com"
#endif

// Ingest endpoint. INGEST_HTTPS 1 enables TLS verified against the pinned
// Root CA in ca_cert.h.
#define INGEST_URL INGEST_BASE_URL "/readings"

// Scheme of the ingest URL. 1 enables TLS (verified against ca_cert.h), 0 uses
// plain http. Keep it consistent with the scheme in INGEST_BASE_URL.
#ifndef INGEST_HTTPS
#define INGEST_HTTPS 1
#endif

// Heartbeat endpoint reporting base-station health counters.
#define STATUS_URL INGEST_BASE_URL "/status"

// HTTP Basic Auth credentials for the ingest endpoint. Override in gitignored
// src/base-station/secrets.h before flashing.
#ifndef INGEST_AUTH_USER
#define INGEST_AUTH_USER "node"
#endif
#ifndef INGEST_AUTH_PASSWORD
#define INGEST_AUTH_PASSWORD "changeme"
#endif

// Node id reported to the ingest service.
#define NODE_ID "weather-mast"

// Wind vane calibration offset in degrees, added to incoming wind_angle
// (wrapped to [0, 360)). Zeroed now that calibration lives on the control node.
// Override in gitignored src/base-station/secrets.h if needed.
#ifndef WIND_VANE_CALIBRATION_OFFSET
#define WIND_VANE_CALIBRATION_OFFSET 0.0f
#endif

// NTP server used to timestamp received readings.
#define NTP_SERVER "pool.ntp.org"
// Wait per sync attempt for one NTP response.
#define NTP_SYNC_TIMEOUT_MS 10000uL
// Sleep after a successful sync, roughly 12 hours.
#define NTP_RESYNC_INTERVAL_MS 43200000uL
// Sleep after a failed sync before trying again.
#define NTP_RETRY_INTERVAL_MS 900000uL
#define WIFI_CONNECT_TIMEOUT_MS 15000uL
#define WIFI_RECONNECT_DELAY_MS 5000uL
// Cap WiFi TX power for indoor APs.
#define WIFI_TX_POWER WIFI_POWER_11dBm

// =============================================================================
// Radio pins (LOLIN S3 Mini)
// =============================================================================

#define RADIO_CS_PIN 16
#define RADIO_GDO0_PIN 18
#define SCK_PIN 12
#define MISO_PIN 13
#define MOSI_PIN 11
// CC1101 TX output power in dBm (valid 433 MHz steps: -30, -20, -15, -10, 0, 5, 7, 10).
#define RADIO_TX_POWER_DBM 10

// =============================================================================
// Delivery policy
// =============================================================================

// How many readings the outbox holds while the network is unavailable. At one
// reading every 3 minutes this is roughly six hours of buffering.
#define OUTBOX_CAPACITY 120
// Largest batch flushed in one HTTP request.
#define BATCH_FLUSH_MAX 12
// Payload buffer for a full batch. Keep above the largest possible payload.
#define INGEST_BUFFER_SIZE 8192
// Delay between status heartbeat posts.
#define STATUS_HEARTBEAT_INTERVAL_MS 60000uL
// HTTP connect and transfer timeout.
#define HTTP_TIMEOUT_MS 8000uL
// Fallback wait between outbox polls when idle (wakes immediately on RX notification).
#define FLUSH_IDLE_DELAY_MS 10000uL
// Exponential backoff bounds for transient failures.
#define BACKOFF_MIN_MS 2000uL
#define BACKOFF_MAX_MS 120000uL
#define BACKOFF_MULTIPLIER 3

// =============================================================================
// Watchdog and radio self-healing
// =============================================================================

// Hardware watchdog timeout covering WiFi connect + HTTP request latency.
#define WATCHDOG_TIMEOUT_MS 30000uL
// Re-initialize the CC1101 receiver if no valid frame arrives within 15 minutes
// (5 x 3-minute control-node report cadence).
#define RADIO_SILENCE_REINIT_MS 900000uL
// Boots in a row without receiving a valid frame or flushing a batch flag a crash loop.
#define BOOT_CRASH_THRESHOLD 4

// =============================================================================
// NVS counters
// =============================================================================

#define NVS_NAMESPACE "base"
#define NVS_KEY_BOOTS "boots"
#define NVS_KEY_LAST_ERR "lasterr"
#define NVS_KEY_RECEIVED "recv"
#define NVS_KEY_SENT "sent"
#define NVS_KEY_DROPPED "drop"
#define NVS_KEY_FRAMES_INVALID "binv"
#define NVS_KEY_BUFFER_DROPPED "bdrop"
#define NVS_KEY_LAST_HTTP "http"

#endif // BASE_CONFIG_H
