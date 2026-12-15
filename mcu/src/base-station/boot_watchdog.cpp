#include "boot_watchdog.h"

#include "config.h"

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
