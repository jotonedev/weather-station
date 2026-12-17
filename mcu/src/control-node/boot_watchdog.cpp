#include "boot_watchdog.h"

#include <Arduino.h>
#include <PowerManagement.h>
#include <algorithm>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>

#include "constants.h"

namespace {

power_management::PowerManagement& nodePowerManagement() {
    static power_management::PowerManagement s_powerManagement;
    return s_powerManagement;
}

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
    nodePowerManagement().setup([](const char* tag) { nodeWatchdog().storeLastError(tag); });
}

bool isPowerManagementOk() {
    return nodePowerManagement().isOk();
}

void setLightSleepInhibited(bool inhibit) {
    nodePowerManagement().setLightSleepInhibited(inhibit);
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
