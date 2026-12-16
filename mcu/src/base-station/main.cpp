#include <Arduino.h>
#include <atomic>
#include <driver/gpio.h>
#include <esp_task_wdt.h>
#include <freertos/task.h>
#include <time.h>

#include <ARQ.h>
#include <Ingest.h>
#include <Outbox.h>
#include <RadioAdapter.h>
#include <SequenceGap.h>
#include <Weather.h>
#include <cc1101.h>

#include "boot_watchdog.h"
#include "config.h"
#include "counters_nvs.h"
#include "outbox_sender.h"
#include "power_management.h"
#include "rtc_outbox.h"
#include "wifi_ntp_http.h"

CC1101::Radio radio(RADIO_CS_PIN, SCK_PIN, MISO_PIN, MOSI_PIN, RADIO_GDO0_PIN);
CC1101RadioAdapter radioAdapter(radio);
ARQ::ARQ arq(radioAdapter, weather::kBaseStationAddr);

static RtcOutbox rtcOutbox;
static CountersNvs countersNvs;
static char nodeId[32] = "unknown";
static uint32_t lastRadioRxMs = 0;

// Heartbeats updated by background tasks and verified before feeding the hardware watchdog.
static std::atomic<uint32_t> lastSenderHeartbeatMs{0};
static std::atomic<uint32_t> lastNtpHeartbeatMs{0};
static TaskHandle_t radioRxTaskHandle = nullptr;

// Written by loop() on Core 1 and read by OutboxSender on Core 0, so it needs
// an atomic to avoid a data race.
static std::atomic<uint32_t> framesMissed{0};
static sequencegap::Tracker controlSeqTracker;

// True once NTP has set the clock. Written by the NTP sync task, read by the
// loop when stamping received readings.
static std::atomic<bool> clockSynced{false};
static bool prevGdo0High = false;

void IRAM_ATTR onRadioPacketIsr() {
    gpio_intr_disable(static_cast<gpio_num_t>(RADIO_GDO0_PIN));
    if (radioRxTaskHandle != nullptr) {
        BaseType_t higherPriorityWoken = pdFALSE;
        vTaskNotifyGiveFromISR(radioRxTaskHandle, &higherPriorityWoken);
        portYIELD_FROM_ISR(higherPriorityWoken);
    }
}

void handleMessage(const ARQ::Message& message, const uint8_t* frame) {
    if (message.type != ARQ::DATA_FRAME || message.source != weather::kControlNodeAddr) {
        return;
    }
    if (message.length != sizeof(WeatherData)) {
        countersNvs.incrementFramesInvalid();
        return;
    }
    WeatherData data;
    if (!weather::unpackWeatherData(frame, message.length, data)) {
        countersNvs.incrementFramesInvalid();
        return;
    }
    // Only valid frames advance the sequence baseline.
    uint32_t const missed = controlSeqTracker.observe(message.sequence);
    if (missed > 0) {
        framesMissed.fetch_add(missed, std::memory_order_relaxed);
    }

    uint32_t nowMs = millis();
    lastRadioRxMs = nowMs;

    PendingReading entry = {};
    entry.data = data;
    entry.sequence = message.sequence;
    entry.rxRssi = arq.getLastRSSI();
    entry.rxLqi = arq.getLastLQI();
    entry.receivedMs = nowMs;

    const bool synced = clockSynced.load(std::memory_order_acquire);
    uint32_t nowEpoch = synced ? static_cast<uint32_t>(time(nullptr)) : 0;
    bool evicted = false;
    bool pushed = rtcOutbox.pushReading(entry, synced, nowEpoch, evicted);
    countersNvs.incrementReceived(!pushed || evicted);
    countersNvs.setLastNodeHealth(data.health);
    if (pushed) {
        notifyOutboxSender();
    }
    nodeWatchdog().markHealthyBoot();
}

void initRadioAndListen(bool isReinit) {
    LightSleepGuard sleepGuard;
    radioRxTaskHandle = xTaskGetCurrentTaskHandle();
    arq.setPacketInterruptCallback(onRadioPacketIsr);

    const ARQ::Status radioStatus =
        arq.initializeCC1101(weather::kArqPacketLength, RADIO_TX_POWER_DBM);
    if (isReinit) {
        countersNvs.incrementRadioResyncs();
    }
    if (radioStatus != ARQ::STATUS_OK) {
        Serial.printf("[ERROR] Radio %s failed, status %d\n",
                      isReinit ? "re-init" : "initialization", radioStatus);
        nodeWatchdog().storeLastError(isReinit ? "radio_reinit" : "radio_init");
    } else if (arq.startReceiveData(weather::kBaseStationAddr) != ARQ::STATUS_OK) {
        Serial.println(isReinit ? "[ERROR] Failed to restart receiving"
                                : "[ERROR] Failed to start receiving");
        nodeWatchdog().storeLastError("radio_rx");
    } else if (isReinit) {
        Serial.println("[OK] Radio re-initialized and listening");
    } else {
        Serial.println("[OK] Radio initialized");
        Serial.println("[OK] Listening mode active");
    }
    lastRadioRxMs = millis();
}

void setup() {
    Serial.begin(115200);
    delay(200);
    Serial.println("\n==================================");
    Serial.println("  Base Station Starting");
    Serial.println("==================================");

    // Disable Bluetooth to save power and reduce 2.4 GHz coexistence interference.
    btStop();

    nodeWatchdog().setupWatchdog();
    nodeWatchdog().loadBootCounter();
    setupPowerManagement();

    if (!sanitizeNodeId(NODE_ID, nodeId, sizeof(nodeId))) {
        snprintf(nodeId, sizeof(nodeId), "station");
    }

    rtcOutbox.init();
    countersNvs.init();
    countersNvs.load();

    const uint32_t nowMs = millis();
    lastSenderHeartbeatMs.store(nowMs, std::memory_order_release);
    lastNtpHeartbeatMs.store(nowMs, std::memory_order_release);

    initRadioAndListen(false);
    (void)armRadioGdo0Wakeup(arq.getState() == ARQ::RadioState::RECEIVING, prevGdo0High);

    const bool ntpStarted = startNtpSyncTask(rtcOutbox, clockSynced, lastNtpHeartbeatMs);
    const bool senderStarted = startOutboxSenderTask(rtcOutbox, countersNvs, nodeId, clockSynced,
                                                     framesMissed, lastSenderHeartbeatMs);
    if (!ntpStarted || !senderStarted) {
        Serial.println("[ERROR] Base station task start failed");
        nodeWatchdog().storeLastError("task_start");
    }
    Serial.printf("Outbox capacity %d, node id %s\n", OUTBOX_CAPACITY, nodeId);
}

void loop() {
    if (tasksHealthy(lastSenderHeartbeatMs.load(std::memory_order_acquire),
                     lastNtpHeartbeatMs.load(std::memory_order_acquire))) {
        esp_task_wdt_reset();
    }

    {
        LightSleepGuard sleepGuard;
        arq.poll();
    }

    if (arq.available()) {
        uint8_t frame[weather::kMaxWirePayload];
        ARQ::Message message;
        if (arq.readMessage(message, frame, sizeof(frame)) == ARQ::STATUS_OK) {
            handleMessage(message, frame);
        }
    }

    const uint32_t now = millis();
    // Re-sync the CC1101 receiver if no valid frame has arrived within RADIO_SILENCE_REINIT_MS.
    if (static_cast<int32_t>(now - lastRadioRxMs) >=
        static_cast<int32_t>(RADIO_SILENCE_REINIT_MS)) {
        Serial.println("[WARN] Radio silence threshold exceeded, re-initializing CC1101");
        initRadioAndListen(true);
    } else if (arq.getState() != ARQ::RadioState::RECEIVING) {
        // Keep the receiver armed. A crash or re-init leaves the radio idle.
        LightSleepGuard sleepGuard;
        arq.startReceiveData(weather::kBaseStationAddr);
    }

    static uint32_t lastDiag = 0;
    if (now - lastDiag >= 60000uL) {
        lastDiag = now;
        logBaseDiagnostics(now, countersNvs, rtcOutbox, arq,
                           framesMissed.load(std::memory_order_relaxed));
    }

    waitForRadioWakeup(arq.getState() == ARQ::RadioState::RECEIVING, prevGdo0High);
}
