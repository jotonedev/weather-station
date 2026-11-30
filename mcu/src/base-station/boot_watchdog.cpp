#include "boot_watchdog.h"

#include <BootWatchdog.h>

#include "config.h"

namespace {

boot_watchdog::BootWatchdog s_watchdog({
    NVS_NAMESPACE,
    NVS_KEY_BOOTS,
    NVS_KEY_LAST_ERR,
    WATCHDOG_TIMEOUT_MS,
    BOOT_CRASH_THRESHOLD,
});

} // namespace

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

bool tasksHealthy(uint32_t senderHb, uint32_t ntpHb) {
    const boot_watchdog::TaskHeartbeat tasks[2] = {
        {"OutboxSender", "sender_wdt", senderHb},
        {"NtpSync", "ntp_wdt", ntpHb},
    };
    return s_watchdog.tasksHealthy(tasks, 2);
}
