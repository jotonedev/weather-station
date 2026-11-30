#include "boot_watchdog.h"

#include <Arduino.h>
#include <BootWatchdog.h>
#include <esp_pm.h>

#include "constants.h"

namespace {

boot_watchdog::BootWatchdog s_watchdog({
    NVS_NAMESPACE,
    NVS_KEY_BOOTS,
    NVS_KEY_LAST_ERR,
    WATCHDOG_TIMEOUT_MS,
    BOOT_CRASH_THRESHOLD,
});

} // namespace

void setupPowerManagement() {
    esp_pm_config_t pmConfig = {
        .max_freq_mhz = 80,
        .min_freq_mhz = 80,
        .light_sleep_enable = true,
    };
    esp_err_t pmErr = esp_pm_configure(&pmConfig);
    if (pmErr == ESP_OK) {
        Serial.println("[OK] Automatic light sleep configured");
    } else if (pmErr == ESP_ERR_NOT_SUPPORTED) {
        // Prebuilt Arduino ESP32 core disables CONFIG_FREERTOS_USE_TICKLESS_IDLE.
        Serial.println("[INFO] Automatic light sleep unsupported in prebuilt Arduino core "
                       "(requires tickless idle)");
    } else {
        Serial.printf("[WARN] Power management config returned %d\n", pmErr);
    }
}

void setupWatchdog() {
    s_watchdog.setupWatchdog();
}

void loadBootCounter() {
    s_watchdog.loadBootCounter();
}

void markHealthyBoot() {
    s_watchdog.markHealthyBoot();
}

void storeLastError(const char* tag) {
    s_watchdog.storeLastError(tag);
}

uint32_t getBootCount() {
    return s_watchdog.bootCount();
}

uint8_t getLastResetReason() {
    return s_watchdog.lastResetReason();
}

bool tasksHealthy(uint32_t anemoHb, uint32_t vaneHb, uint32_t rainHb) {
    const boot_watchdog::TaskHeartbeat tasks[3] = {
        {"Anemometer", "anemo_wdt", anemoHb},
        {"WindVane", "vane_wdt", vaneHb},
        {"RainMeter", "rain_wdt", rainHb},
    };
    return s_watchdog.tasksHealthy(tasks, 3);
}
