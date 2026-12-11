#include "status_heartbeat.h"

#include <Arduino.h>
#include <WiFi.h>
#include <atomic>
#include <cstdio>
#include <ctime>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>

#include "boot_watchdog.h"
#include "config.h"
#include "counters_nvs.h"
#include "wifi_ntp_http.h"

namespace {

constexpr size_t kStatusPayloadSize = 512;

struct StatusTaskArgs {
    CountersNvs* counters;
    const char* nodeId;
    std::atomic<uint32_t>* framesMissed;
    std::atomic<uint32_t>* heartbeatMs;
};
StatusTaskArgs s_statusArgs = {};

void statusHeartbeatTask(void* param) {
    auto* args = static_cast<StatusTaskArgs*>(param);
    CountersNvs& counters = *args->counters;
    const char* nodeId = args->nodeId;
    std::atomic<uint32_t>& framesMissed = *args->framesMissed;
    std::atomic<uint32_t>& heartbeatMs = *args->heartbeatMs;

    static char payload[kStatusPayloadSize];
    heartbeatMs.store(millis(), std::memory_order_release);

    while (true) {
        heartbeatMs.store(millis(), std::memory_order_release);
        if (WiFi.status() != WL_CONNECTED) {
            delayWithHeartbeat(heartbeatMs, WIFI_RECONNECT_DELAY_MS);
            continue;
        }
        if (INGEST_HTTPS && time(nullptr) < kClockSyncedEpoch) {
            delayWithHeartbeat(heartbeatMs, WIFI_RECONNECT_DELAY_MS);
            continue;
        }

        BaseCounters snap = counters.snapshot();
        int const len = snprintf(
            payload, sizeof(payload),
            "{\"node_id\":\"%s\",\"boot_count\":%lu,\"reset_reason\":%u,"
            "\"radio_resyncs\":%lu,\"frames_invalid\":%lu,\"dropped\":%lu,"
            "\"buffer_dropped\":%lu,\"last_http_code\":%d,"
            "\"frames_missed\":%lu}",
            nodeId, static_cast<unsigned long>(nodeWatchdog().bootCount()),
            nodeWatchdog().lastResetReason(), static_cast<unsigned long>(snap.radioResyncs),
            static_cast<unsigned long>(snap.framesInvalid),
            static_cast<unsigned long>(snap.dropped),
            static_cast<unsigned long>(snap.bufferDropped), snap.lastHttpCode,
            static_cast<unsigned long>(framesMissed.load(std::memory_order_relaxed)));
        if (len <= 0 || static_cast<size_t>(len) >= sizeof(payload)) {
            Serial.println("[WARN] Status payload too large");
            delayWithHeartbeat(heartbeatMs, STATUS_HEARTBEAT_INTERVAL_MS);
            continue;
        }

        int const httpCode = postToIngest(STATUS_URL, payload, heartbeatMs);
        Serial.printf("[Status] POST /status -> %d\n", httpCode);
        delayWithHeartbeat(heartbeatMs, STATUS_HEARTBEAT_INTERVAL_MS);
    }
}

} // namespace

bool startStatusHeartbeatTask(CountersNvs& counters, const char* nodeId,
                              std::atomic<uint32_t>& framesMissed,
                              std::atomic<uint32_t>& statusHeartbeatMs) {
    s_statusArgs.counters = &counters;
    s_statusArgs.nodeId = nodeId;
    s_statusArgs.framesMissed = &framesMissed;
    s_statusArgs.heartbeatMs = &statusHeartbeatMs;
    const BaseType_t res = xTaskCreatePinnedToCore(statusHeartbeatTask, "StatusHeartbeat", 8192,
                                                   &s_statusArgs, 1, nullptr, 0);
    return res == pdPASS;
}
