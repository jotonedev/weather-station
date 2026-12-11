#ifdef ARDUINO

#include "BootWatchdog.h"

#include <Arduino.h>
#include <Preferences.h>
#include <esp_system.h>
#include <esp_task_wdt.h>

#if !defined(DEBUG_SERIAL) || DEBUG_SERIAL
#define WDT_LOG_PRINTF(...) Serial.printf(__VA_ARGS__)
#else
#define WDT_LOG_PRINTF(...)                                                                        \
    do {                                                                                           \
        if (false) {                                                                               \
            Serial.printf(__VA_ARGS__);                                                            \
        }                                                                                          \
    } while (0)
#endif

namespace boot_watchdog {

BootWatchdog::BootWatchdog(const BootWatchdogConfig& config) : config_(config) {}

void BootWatchdog::setupWatchdog() {
    esp_task_wdt_config_t wdtConfig = {};
    wdtConfig.timeout_ms = config_.watchdogTimeoutMs;
    wdtConfig.idle_core_mask = 0;
    wdtConfig.trigger_panic = true;
    esp_err_t initResult = esp_task_wdt_init(&wdtConfig);
    if (initResult == ESP_ERR_INVALID_STATE) {
        // Arduino-ESP32 pre-initializes TWDT with a 5 s default; reconfigure it.
        initResult = esp_task_wdt_reconfigure(&wdtConfig);
    }
    const esp_err_t statusResult = esp_task_wdt_status(nullptr);
    esp_err_t addResult = (statusResult == ESP_OK) ? ESP_OK : statusResult;
    if (statusResult == ESP_ERR_NOT_FOUND) {
        addResult = esp_task_wdt_add(nullptr);
    }
    if (initResult != ESP_OK || addResult != ESP_OK) {
        WDT_LOG_PRINTF("[WARN] Watchdog setup init=%d add=%d\n", initResult, addResult);
    }
}

void BootWatchdog::loadBootCounter() {
    const esp_reset_reason_t resetReason = esp_reset_reason();
    Preferences prefs;
    if (!prefs.begin(config_.nvsNamespace, false)) {
        bootState_.load(0, static_cast<uint8_t>(resetReason), config_.crashThreshold);
        return;
    }

    const String lastErr = prefs.getString(config_.keyLastErr, "");
    if (lastErr.length() > 0) {
        prefs.remove(config_.keyLastErr);
    }

    const uint32_t persistedBoots = prefs.getUInt(config_.keyBoots, 0);
    const BootLoadResult loaded =
        bootState_.load(persistedBoots, static_cast<uint8_t>(resetReason), config_.crashThreshold);
    prefs.putUInt(config_.keyBoots, loaded.bootCount);
    prefs.end();

    WDT_LOG_PRINTF("[INFO] Boot #%lu resetReason=%d\n",
                   static_cast<unsigned long>(loaded.bootCount), static_cast<int>(resetReason));
    if (lastErr.length() > 0) {
        WDT_LOG_PRINTF("[WARN] Previous last error: %s\n", lastErr.c_str());
    }
    if (loaded.crashLoop) {
        WDT_LOG_PRINTF("[WARN] Boot counter %lu, possible crash loop\n",
                       static_cast<unsigned long>(loaded.bootCount));
    }
}

void BootWatchdog::markHealthyBoot() {
    if (!bootState_.tryMarkHealthy()) {
        return;
    }
    Preferences prefs;
    if (prefs.begin(config_.nvsNamespace, false)) {
        prefs.putUInt(config_.keyBoots, 0);
        prefs.end();
    }
}

void BootWatchdog::storeLastError(const char* tag) {
    Preferences prefs;
    if (prefs.begin(config_.nvsNamespace, false)) {
        prefs.putString(config_.keyLastErr, tag);
        prefs.end();
    }
}

bool BootWatchdog::tasksHealthy(const TaskHeartbeat* tasks, size_t count) {
    const HeartbeatCheckResult res =
        heartbeatMonitor_.check(millis(), config_.watchdogTimeoutMs, tasks, count);
    if (res.newlyStalled) {
        WDT_LOG_PRINTF("[ERROR] %s task stalled\n",
                       res.stalledTaskName != nullptr ? res.stalledTaskName : "unknown");
        if (res.stalledErrorTag != nullptr) {
            storeLastError(res.stalledErrorTag);
        }
    }
    return res.allHealthy;
}

} // namespace boot_watchdog

#endif // ARDUINO
