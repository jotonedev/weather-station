#include "outbox_sender.h"

#include <Arduino.h>
#include <WiFi.h>
#include <atomic>
#include <cstdio>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>
#include <time.h>

#include <Ingest.h>
#include <Outbox.h>

#include "boot_watchdog.h"
#include "config.h"
#include "counters_nvs.h"
#include "rtc_outbox.h"
#include "wifi_ntp_http.h"

namespace {

constexpr size_t kStatusPayloadSize = 512;

struct SenderTaskArgs {
    RtcOutbox* outbox;
    CountersNvs* counters;
    const char* nodeId;
    std::atomic<bool>* clockSynced;
    std::atomic<uint32_t>* framesMissed;
    std::atomic<uint32_t>* heartbeatMs;
};

SenderTaskArgs s_senderArgs = {};
std::atomic<TaskHandle_t> s_senderTaskHandle{nullptr};

void maybeSendStatusHeartbeat(CountersNvs& counters, const char* nodeId,
                              std::atomic<uint32_t>& framesMissed,
                              std::atomic<uint32_t>& heartbeatMs, uint32_t& lastStatusSentMs,
                              bool& hasSentStatus) {
    uint32_t const now = millis();
    if (hasSentStatus && now - lastStatusSentMs < STATUS_HEARTBEAT_INTERVAL_MS) {
        return;
    }
    if (INGEST_HTTPS && time(nullptr) < kClockSyncedEpoch) {
        return;
    }

    static char statusPayload[kStatusPayloadSize];
    BaseCounters snap = counters.snapshot();
    int const len = snprintf(
        statusPayload, sizeof(statusPayload),
        "{\"node_id\":\"%s\",\"boot_count\":%lu,\"reset_reason\":%u,"
        "\"radio_resyncs\":%lu,\"frames_invalid\":%lu,\"dropped\":%lu,"
        "\"buffer_dropped\":%lu,\"last_http_code\":%d,"
        "\"frames_missed\":%lu}",
        nodeId, static_cast<unsigned long>(nodeWatchdog().bootCount()),
        nodeWatchdog().lastResetReason(), static_cast<unsigned long>(snap.radioResyncs),
        static_cast<unsigned long>(snap.framesInvalid), static_cast<unsigned long>(snap.dropped),
        static_cast<unsigned long>(snap.bufferDropped), snap.lastHttpCode,
        static_cast<unsigned long>(framesMissed.load(std::memory_order_relaxed)));
    if (len <= 0 || static_cast<size_t>(len) >= sizeof(statusPayload)) {
        Serial.println("[WARN] Status payload too large");
        lastStatusSentMs = now;
        hasSentStatus = true;
        return;
    }

    int const httpCode = postToIngest(STATUS_URL, statusPayload, heartbeatMs);
    Serial.printf("[Status] POST /status -> %d\n", httpCode);
    lastStatusSentMs = millis();
    hasSentStatus = true;
}

void outboxSenderTask(void* param) {
    auto* args = static_cast<SenderTaskArgs*>(param);
    RtcOutbox& outbox = *args->outbox;
    CountersNvs& counters = *args->counters;
    const char* nodeId = args->nodeId;
    std::atomic<bool>& clockSynced = *args->clockSynced;
    std::atomic<uint32_t>& framesMissed = *args->framesMissed;
    std::atomic<uint32_t>& heartbeatMs = *args->heartbeatMs;

    static PendingReading batch[BATCH_FLUSH_MAX];
    static IngestReading ingestBatch[BATCH_FLUSH_MAX];
    static char payload[INGEST_BUFFER_SIZE];

    BackoffPolicy backoff = {BACKOFF_MIN_MS, BACKOFF_MAX_MS, BACKOFF_MULTIPLIER, 0};
    uint8_t retryIndex = 0;
    uint32_t lastStatusSentMs = 0;
    bool hasSentStatus = false;
    heartbeatMs.store(millis(), std::memory_order_release);

    while (true) {
        heartbeatMs.store(millis(), std::memory_order_release);
        if (WiFi.status() != WL_CONNECTED) {
            resetIngestClient();
            ensureWifi(heartbeatMs);
            retryIndex = 0;
            if (WiFi.status() != WL_CONNECTED) {
                delayWithHeartbeat(heartbeatMs, WIFI_RECONNECT_DELAY_MS);
                continue;
            }
        }

        maybeSendStatusHeartbeat(counters, nodeId, framesMissed, heartbeatMs, lastStatusSentMs,
                                 hasSentStatus);

        if (!clockSynced.load(std::memory_order_acquire)) {
            retryIndex = 0;
            counters.snapshotIfDue(millis());
            delayWithHeartbeat(heartbeatMs, FLUSH_IDLE_DELAY_MS);
            continue;
        }

        uint32_t nowEpoch = static_cast<uint32_t>(time(nullptr));
        bool syncedNow = nowEpoch >= static_cast<uint32_t>(kClockSyncedEpoch);
        size_t batchCount = outbox.peekBatch(batch, BATCH_FLUSH_MAX, syncedNow, nowEpoch, millis());
        if (batchCount == 0) {
            retryIndex = 0;
            counters.snapshotIfDue(millis());
            heartbeatMs.store(millis(), std::memory_order_release);
            (void)ulTaskNotifyTake(pdTRUE, pdMS_TO_TICKS(FLUSH_IDLE_DELAY_MS));
            heartbeatMs.store(millis(), std::memory_order_release);
            continue;
        }

        bool allTimestamped = true;
        BaseCounters countersSnap = counters.snapshot();
        for (size_t i = 0; i < batchCount; i++) {
            if (batch[i].receivedAt == 0) {
                allTimestamped = false;
                break;
            }
            ingestBatch[i].data = batch[i].data;
            ingestBatch[i].epoch = batch[i].receivedAt;
            ingestBatch[i].rxRssi = batch[i].rxRssi;
            ingestBatch[i].rxLqi = batch[i].rxLqi;
            ingestBatch[i].bufferDropped = countersSnap.bufferDropped;
        }
        if (!allTimestamped) {
            counters.snapshotIfDue(millis());
            delayWithHeartbeat(heartbeatMs, FLUSH_IDLE_DELAY_MS);
            continue;
        }

        int payloadLength = buildBatchPayload(ingestBatch, batchCount, nodeId, payload,
                                              sizeof(payload), WIND_VANE_CALIBRATION_OFFSET);
        if (payloadLength <= 0) {
            // Payload builder should never fail with valid inputs, drop as a
            // safety net so the outbox drains.
            outbox.popCount(batchCount);
            counters.recordDropped(static_cast<uint32_t>(batchCount), 0);
            retryIndex = 0;
            continue;
        }

        char respBuf[256];
        int httpCode = postToIngest(INGEST_URL, payload, heartbeatMs, respBuf, sizeof(respBuf));

        if (httpCode >= 200 && httpCode < 300) {
            Serial.printf("[Readings] POST /readings -> %d (batch=%u)\n", httpCode,
                          static_cast<unsigned>(batchCount));
            outbox.popCount(batchCount);
            counters.recordSent(static_cast<uint32_t>(batchCount), httpCode);
            retryIndex = 0;
            nodeWatchdog().markHealthyBoot();
        } else if (isTransientHttpStatus(httpCode)) {
            Serial.printf("[WARN] POST /readings transient -> %d (batch=%u)\n", httpCode,
                          static_cast<unsigned>(batchCount));
            counters.setLastHttpCode(httpCode);
            // Keep the batch buffered and retry with backoff.
            retryIndex++;
            uint32_t delayMs = backoffDelayMs(backoff, retryIndex);
            delayWithHeartbeat(heartbeatMs, delayMs);
        } else {
            // Permanent client error, the payload will never succeed. Drop the
            // oldest entry and try the rest on the next pass.
            Serial.printf("[ERROR] POST /readings rejected -> %d (batch=%u) resp=%s payload=%s\n",
                          httpCode, static_cast<unsigned>(batchCount), respBuf, payload);
            outbox.popCount(1);
            counters.recordDropped(1, httpCode);
            retryIndex = 0;
        }
        counters.snapshotIfDue(millis());
    }
}

} // namespace

bool startOutboxSenderTask(RtcOutbox& outbox, CountersNvs& counters, const char* nodeId,
                           std::atomic<bool>& clockSynced, std::atomic<uint32_t>& framesMissed,
                           std::atomic<uint32_t>& senderHeartbeatMs) {
    s_senderArgs.outbox = &outbox;
    s_senderArgs.counters = &counters;
    s_senderArgs.nodeId = nodeId;
    s_senderArgs.clockSynced = &clockSynced;
    s_senderArgs.framesMissed = &framesMissed;
    s_senderArgs.heartbeatMs = &senderHeartbeatMs;
    TaskHandle_t created = nullptr;
    const BaseType_t res = xTaskCreatePinnedToCore(outboxSenderTask, "OutboxSender", 8192,
                                                   &s_senderArgs, 1, &created, 0);
    if (res == pdPASS) {
        s_senderTaskHandle.store(created, std::memory_order_release);
        return true;
    }
    return false;
}

void notifyOutboxSender() {
    const TaskHandle_t handle = s_senderTaskHandle.load(std::memory_order_acquire);
    if (handle != nullptr) {
        xTaskNotifyGive(handle);
    }
}
