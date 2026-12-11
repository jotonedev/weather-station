#include "boot_watchdog.h"

#include <Arduino.h>
#include <esp_pm.h>

#include "constants.h"
#include "debug_log.h"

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
    if (pmErr == ESP_OK) {
        DBG_PRINTLN("[OK] Automatic light sleep configured");
    } else if (pmErr == ESP_ERR_NOT_SUPPORTED) {
        // Prebuilt Arduino ESP32 core disables CONFIG_FREERTOS_USE_TICKLESS_IDLE.
        DBG_PRINTLN("[INFO] Automatic light sleep unsupported in prebuilt Arduino core "
                    "(requires tickless idle)");
    } else {
        DBG_PRINTF("[WARN] Power management config returned %d\n", pmErr);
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
