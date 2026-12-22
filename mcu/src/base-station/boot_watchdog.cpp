#include "boot_watchdog.h"

#include <Arduino.h>
#include <WiFi.h>

#include <ARQ.h>
#include <Weather.h>

#include "config.h"
#include "counters_nvs.h"
#include "power_management.h"
#include "rtc_outbox.h"

boot_watchdog::BootWatchdog& nodeWatchdog() {
    static boot_watchdog::BootWatchdog s_watchdog({
        .nvsNamespace = NVS_NAMESPACE,
        .keyBoots = NVS_KEY_BOOTS,
        .keyLastErr = NVS_KEY_LAST_ERR,
        .watchdogTimeoutMs = WATCHDOG_TIMEOUT_MS,
        .crashThreshold = BOOT_CRASH_THRESHOLD,
    });
    return s_watchdog;
}

bool tasksHealthy(uint32_t senderHb, uint32_t ntpHb) {
    const boot_watchdog::TaskHeartbeat tasks[2] = {
        {.name = "OutboxSender", .errorTag = "sender_wdt", .lastHeartbeatMs = senderHb},
        {.name = "NtpSync", .errorTag = "ntp_wdt", .lastHeartbeatMs = ntpHb},
    };
    return nodeWatchdog().tasksHealthy(tasks, 2);
}

void logBaseDiagnostics(uint32_t nowMs, CountersNvs& counters, RtcOutbox& outbox, ARQ::ARQ& arq,
                        uint32_t missedFrames) {
    const BaseCounters snap = counters.snapshot();
    const size_t queued = outbox.count();
    SystemHealthData diagHealth = {};
    const bool diagHasHealth = counters.getLastNodeHealth(diagHealth);
    uint8_t marcstate = 0;
    {
        LightSleepGuard sleepGuard;
        marcstate = arq.getRadioMarcstate();
    }
    Serial.printf(
        "[Diag] up=%lu boots=%lu outbox=%u rssi=%d lqi=%u wifiRssi=%d state=%d marc=0x%02X "
        "resyncs=%lu http=%d pmOk=%d usb=%d | recv=%lu dup=%lu sent=%lu drop=%lu inv=%lu "
        "bufdrop=%lu missed=%lu\n",
        nowMs / 1000uL, static_cast<unsigned long>(nodeWatchdog().bootCount()),
        static_cast<unsigned>(queued), arq.getLastRSSI(), arq.getLastLQI(), WiFi.RSSI(),
        static_cast<int>(arq.getState()), marcstate, static_cast<unsigned long>(snap.radioResyncs),
        snap.lastHttpCode, isPowerManagementOk() ? 1 : 0, isUsbSerialConnected() ? 1 : 0,
        static_cast<unsigned long>(snap.received),
        static_cast<unsigned long>(arq.getRxDuplicateCount()),
        static_cast<unsigned long>(snap.sent), static_cast<unsigned long>(snap.dropped),
        static_cast<unsigned long>(snap.framesInvalid),
        static_cast<unsigned long>(snap.bufferDropped), static_cast<unsigned long>(missedFrames));
    if (diagHasHealth) {
        Serial.printf(
            "[Diag] node flags=0x%02X pmsErr=0x%02X rst=%u boots=%u ackRssi=%d ackLqi=%u\n",
            diagHealth.flags, diagHealth.pmsErrorCode, diagHealth.resetReason, diagHealth.bootCount,
            diagHealth.lastAckRssi, diagHealth.lastAckLqi);
    }
    dumpPowerLocksIfUsbConnected();
}
