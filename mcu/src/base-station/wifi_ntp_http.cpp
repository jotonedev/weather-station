#include "wifi_ntp_http.h"

#include <Arduino.h>
#include <HTTPClient.h>
#include <WiFi.h>
#include <WiFiClientSecure.h>
#include <atomic>
#include <cstring>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>
#include <lwip/sockets.h>
#include <time.h>

#if __has_include("ca_cert.h")
#include "ca_cert.h"
#else
// Fallback placeholder for CI builds where gitignored ca_cert.h is absent.
inline constexpr char kIngestRootCaPem[] = "";
#endif
#include "config.h"
#include "rtc_outbox.h"

namespace {

WiFiClientSecure s_secureClient;
HTTPClient s_http;
bool s_caConfigured = false;

void configureTcpKeepAlive(WiFiClientSecure& client) {
    int const fd = client.fd();
    if (fd < 0) {
        return;
    }
    int keepAlive = 1;
    int keepIdle = 45;
    int keepIntvl = 10;
    int keepCnt = 3;
    lwip_setsockopt(fd, SOL_SOCKET, SO_KEEPALIVE, &keepAlive, sizeof(keepAlive));
    lwip_setsockopt(fd, IPPROTO_TCP, TCP_KEEPIDLE, &keepIdle, sizeof(keepIdle));
    lwip_setsockopt(fd, IPPROTO_TCP, TCP_KEEPINTVL, &keepIntvl, sizeof(keepIntvl));
    lwip_setsockopt(fd, IPPROTO_TCP, TCP_KEEPCNT, &keepCnt, sizeof(keepCnt));
}

int postToIngestOnce(const char* url, const char* body, char* responseBuf, size_t responseBufSize) {
    s_http.setReuse(true);
    s_http.setTimeout(HTTP_TIMEOUT_MS);
#if INGEST_HTTPS
    if (!s_caConfigured) {
        s_secureClient.setCACert(kIngestRootCaPem);
        s_caConfigured = true;
    }
    bool const began = s_http.begin(s_secureClient, url);
#else
    bool const began = s_http.begin(url);
#endif
    if (!began) {
        resetIngestClient();
        return -1;
    }
    if (std::strlen(INGEST_AUTH_USER) > 0) {
        s_http.setAuthorization(INGEST_AUTH_USER, INGEST_AUTH_PASSWORD);
    }
    s_http.addHeader("Content-Type", "application/json");
    int const code = s_http.POST(body);
    if (responseBuf != nullptr && responseBufSize > 0 && code >= 400) {
        String const resp = s_http.getString();
        snprintf(responseBuf, responseBufSize, "%s", resp.c_str());
    }
    if (code > 0) {
        configureTcpKeepAlive(s_secureClient);
    }
    s_http.end();
    return code;
}

struct NtpTaskArgs {
    RtcOutbox* outbox;
    std::atomic<bool>* clockSynced;
    std::atomic<uint32_t>* heartbeatMs;
};

NtpTaskArgs s_ntpArgs = {};

void ntpSyncTask(void* param) {
    auto* args = static_cast<NtpTaskArgs*>(param);
    RtcOutbox& outbox = *args->outbox;
    std::atomic<bool>& clockSynced = *args->clockSynced;
    std::atomic<uint32_t>& heartbeatMs = *args->heartbeatMs;

    heartbeatMs.store(millis(), std::memory_order_release);
    while (true) {
        heartbeatMs.store(millis(), std::memory_order_release);
        if (WiFi.status() != WL_CONNECTED) {
            delayWithHeartbeat(heartbeatMs, WIFI_RECONNECT_DELAY_MS);
            continue;
        }
        if (syncClockOnce(heartbeatMs, NTP_SYNC_TIMEOUT_MS)) {
            uint32_t nowEpoch = static_cast<uint32_t>(time(nullptr));
            uint32_t nowMs = millis();
            clockSynced.store(true, std::memory_order_release);
            outbox.backfillTimestamps(nowEpoch, nowMs);
            delayWithHeartbeat(heartbeatMs, NTP_RESYNC_INTERVAL_MS);
        } else {
            if (!clockSynced.load(std::memory_order_acquire)) {
                Serial.println(
                    "[WARN] NTP unreachable, deferring outbox delivery until clock syncs");
            } else {
                Serial.println("[WARN] NTP re-sync failed, keeping the current clock");
            }
            delayWithHeartbeat(heartbeatMs, NTP_RETRY_INTERVAL_MS);
        }
    }
}

} // namespace

void delayWithHeartbeat(std::atomic<uint32_t>& heartbeatMs, uint32_t totalDelayMs) {
    uint32_t remaining = totalDelayMs;
    while (remaining > 0) {
        heartbeatMs.store(millis(), std::memory_order_release);
        uint32_t step = (remaining > 2000uL) ? 2000uL : remaining;
        vTaskDelay(pdMS_TO_TICKS(step));
        remaining -= step;
    }
    heartbeatMs.store(millis(), std::memory_order_release);
}

void ensureWifi(std::atomic<uint32_t>& heartbeatMs) {
    static uint32_t lastAttempt = 0;
    static bool useMaxTxPower = false;
    if (WiFi.status() == WL_CONNECTED) {
        return;
    }
    uint32_t now = millis();
    if (lastAttempt != 0 && now - lastAttempt < WIFI_RECONNECT_DELAY_MS) {
        return;
    }
    lastAttempt = now;

    WiFi.persistent(false);
    WiFi.setAutoReconnect(true);
    WiFi.mode(WIFI_STA);
    WiFi.setSleep(WIFI_PS_MIN_MODEM);
    WiFi.begin(WIFI_SSID, WIFI_PASSWORD);
    WiFi.setTxPower(useMaxTxPower ? WIFI_POWER_19_5dBm : WIFI_TX_POWER);

    uint32_t started = millis();
    while (WiFi.status() != WL_CONNECTED && millis() - started < WIFI_CONNECT_TIMEOUT_MS) {
        heartbeatMs.store(millis(), std::memory_order_release);
        vTaskDelay(pdMS_TO_TICKS(200));
    }
    heartbeatMs.store(millis(), std::memory_order_release);
    if (WiFi.status() == WL_CONNECTED) {
        Serial.printf("[OK] WiFi connected, ip=%s rssi=%d\n", WiFi.localIP().toString().c_str(),
                      WiFi.RSSI());
    } else if (!useMaxTxPower) {
        useMaxTxPower = true;
        Serial.println("[WARN] WiFi connect failed, falling back to max TX power");
    } else {
        Serial.println("[WARN] WiFi connect failed");
    }
}

bool syncClockOnce(std::atomic<uint32_t>& heartbeatMs, uint32_t timeoutMs) {
    configTime(0, 0, NTP_SERVER);
    uint32_t started = millis();
    while (time(nullptr) < kClockSyncedEpoch && millis() - started < timeoutMs) {
        heartbeatMs.store(millis(), std::memory_order_release);
        vTaskDelay(pdMS_TO_TICKS(200));
    }
    heartbeatMs.store(millis(), std::memory_order_release);
    bool synced = time(nullptr) >= kClockSyncedEpoch;
    if (synced) {
        time_t current = time(nullptr);
        struct tm now;
        gmtime_r(&current, &now);
        Serial.printf("[OK] NTP synced %04d-%02d-%02dT%02d:%02d:%02dZ\n", now.tm_year + 1900,
                      now.tm_mon + 1, now.tm_mday, now.tm_hour, now.tm_min, now.tm_sec);
    } else {
        Serial.println("[WARN] NTP sync failed, server unreachable");
    }
    return synced;
}

void resetIngestClient() {
    s_http.end();
    s_secureClient.stop();
}

int postToIngest(const char* url, const char* body, std::atomic<uint32_t>& heartbeatMs,
                 char* responseBuf, size_t responseBufSize) {
    if (responseBuf != nullptr && responseBufSize > 0) {
        responseBuf[0] = '\0';
    }
    if (WiFi.status() != WL_CONNECTED) {
        resetIngestClient();
        return -1;
    }
    heartbeatMs.store(millis(), std::memory_order_release);
    int code = postToIngestOnce(url, body, responseBuf, responseBufSize);
    if (code < 0) {
        // Stale reused socket (e.g. proxy idle close or arduino-esp32 #6165/#6561);
        // reset and retry once.
        resetIngestClient();
        if (WiFi.status() == WL_CONNECTED) {
            heartbeatMs.store(millis(), std::memory_order_release);
            code = postToIngestOnce(url, body, responseBuf, responseBufSize);
        }
    }
    heartbeatMs.store(millis(), std::memory_order_release);
    return code;
}

bool startNtpSyncTask(RtcOutbox& outbox, std::atomic<bool>& clockSynced,
                      std::atomic<uint32_t>& ntpHeartbeatMs) {
    s_ntpArgs.outbox = &outbox;
    s_ntpArgs.clockSynced = &clockSynced;
    s_ntpArgs.heartbeatMs = &ntpHeartbeatMs;
    const BaseType_t res =
        xTaskCreatePinnedToCore(ntpSyncTask, "NtpSync", 4096, &s_ntpArgs, 1, nullptr, 0);
    return res == pdPASS;
}
