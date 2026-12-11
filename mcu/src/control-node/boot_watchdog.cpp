#include "boot_watchdog.h"

#include <Arduino.h>
#include <algorithm>
#include <esp_pm.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>

#include "constants.h"
#include "debug_log.h"

namespace {

bool s_pmConfigOk = false;
esp_pm_lock_handle_t s_noLightSleepLock = nullptr;
bool s_noLightSleepHeld = false;

} // namespace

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

void setupPowerManagement() {
    esp_pm_config_t pmConfig = {
        .max_freq_mhz = 80,
        .min_freq_mhz = 80,
        .light_sleep_enable = true,
    };
    const esp_err_t pmErr = esp_pm_configure(&pmConfig);
    if (pmErr != ESP_OK) {
        s_pmConfigOk = false;
        nodeWatchdog().storeLastError("pm_config");
        DBG_PRINTF("[ERROR] Power management config failed: %d\n", pmErr);
        return;
    }
    const esp_err_t lockErr =
        esp_pm_lock_create(ESP_PM_NO_LIGHT_SLEEP, 0, "active_io", &s_noLightSleepLock);
    if (lockErr != ESP_OK) {
        s_pmConfigOk = false;
        s_noLightSleepLock = nullptr;
        nodeWatchdog().storeLastError("pm_config");
        DBG_PRINTF("[ERROR] PM no-light-sleep lock create failed: %d\n", lockErr);
        return;
    }
    s_pmConfigOk = true;
    DBG_PRINTLN("[OK] Automatic light sleep configured");
}

bool isPowerManagementOk() {
    return s_pmConfigOk;
}

void setLightSleepInhibited(bool inhibit) {
    if (s_noLightSleepLock == nullptr || inhibit == s_noLightSleepHeld) {
        return;
    }
    const esp_err_t err =
        inhibit ? esp_pm_lock_acquire(s_noLightSleepLock) : esp_pm_lock_release(s_noLightSleepLock);
    if (err == ESP_OK) {
        s_noLightSleepHeld = inhibit;
    }
}

bool tasksHealthy(uint32_t anemoHb, uint32_t vaneHb, uint32_t rainHb) {
    const boot_watchdog::TaskHeartbeat tasks[3] = {
        {.name = "Anemometer", .errorTag = "anemo_wdt", .lastHeartbeatMs = anemoHb},
        {.name = "WindVane",
         .errorTag = "vane_wdt",
         .lastHeartbeatMs = vaneHb,
         .timeoutMs = WIND_VANE_WATCHDOG_TIMEOUT_MS},
        {.name = "RainMeter", .errorTag = "rain_wdt", .lastHeartbeatMs = rainHb},
    };
    return nodeWatchdog().tasksHealthy(tasks, 3);
}

void sleepWithWatchdog(uint32_t waitMs) {
    if (waitMs == 0u) {
        return;
    }
    // Cap each wait to half WATCHDOG_TIMEOUT_MS (5 s) so loop() stays permanently subscribed
    // to the hardware Task Watchdog and checks sensor heartbeats at least every 5 s.
    const uint32_t sliceMs = std::min<uint32_t>(waitMs, WATCHDOG_TIMEOUT_MS / 2uL);
    (void)ulTaskNotifyTake(pdTRUE, pdMS_TO_TICKS(sliceMs));
}
