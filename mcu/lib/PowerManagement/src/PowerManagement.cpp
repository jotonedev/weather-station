#ifdef ARDUINO

#include "PowerManagement.h"

#include <Arduino.h>

#if !defined(DEBUG_SERIAL) || DEBUG_SERIAL
#define PM_LOG_PRINTLN(...) Serial.println(__VA_ARGS__)
#define PM_LOG_PRINTF(...) Serial.printf(__VA_ARGS__)
#else
#define PM_LOG_PRINTLN(...)                                                                        \
    do {                                                                                           \
        if (false) {                                                                               \
            Serial.println(__VA_ARGS__);                                                           \
        }                                                                                          \
    } while (0)
#define PM_LOG_PRINTF(...)                                                                         \
    do {                                                                                           \
        if (false) {                                                                               \
            Serial.printf(__VA_ARGS__);                                                            \
        }                                                                                          \
    } while (0)
#endif

namespace power_management {

void PowerManagement::setup(ErrorCallback onError) {
    esp_pm_config_t pmConfig = {
        .max_freq_mhz = 80,
        .min_freq_mhz = 80,
        .light_sleep_enable = true,
    };
    const esp_err_t pmErr = esp_pm_configure(&pmConfig);
    if (pmErr != ESP_OK) {
        ok_ = false;
        if (onError != nullptr) {
            onError("pm_config");
        }
        PM_LOG_PRINTF("[ERROR] Power management config failed: %d\n", pmErr);
        return;
    }
    if (noLightSleepLock_ == nullptr) {
        const esp_err_t lockErr =
            esp_pm_lock_create(ESP_PM_NO_LIGHT_SLEEP, 0, "active_io", &noLightSleepLock_);
        if (lockErr != ESP_OK) {
            ok_ = false;
            noLightSleepLock_ = nullptr;
            if (onError != nullptr) {
                onError("pm_config");
            }
            PM_LOG_PRINTF("[ERROR] PM no-light-sleep lock create failed: %d\n", lockErr);
            return;
        }
    }
    ok_ = true;
    PM_LOG_PRINTLN("[OK] Automatic light sleep configured");
}

void PowerManagement::setLightSleepInhibited(bool inhibit) {
    if (noLightSleepLock_ == nullptr || inhibit == noLightSleepHeld_) {
        return;
    }
    const esp_err_t err =
        inhibit ? esp_pm_lock_acquire(noLightSleepLock_) : esp_pm_lock_release(noLightSleepLock_);
    if (err == ESP_OK) {
        noLightSleepHeld_ = inhibit;
    }
}

bool PowerManagement::acquireNoLightSleepLock() {
    if (noLightSleepLock_ == nullptr) {
        return false;
    }
    return esp_pm_lock_acquire(noLightSleepLock_) == ESP_OK;
}

void PowerManagement::releaseNoLightSleepLock() {
    if (noLightSleepLock_ != nullptr) {
        (void)esp_pm_lock_release(noLightSleepLock_);
    }
}

LightSleepGuard::LightSleepGuard(PowerManagement& pm)
    : pm_(pm), held_(pm.acquireNoLightSleepLock()) {}

LightSleepGuard::~LightSleepGuard() {
    if (held_) {
        pm_.releaseNoLightSleepLock();
    }
}

} // namespace power_management

#endif // ARDUINO
