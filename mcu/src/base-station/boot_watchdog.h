#ifndef BASE_BOOT_WATCHDOG_H
#define BASE_BOOT_WATCHDOG_H

#include <BootWatchdog.h>
#include <cstdint>

boot_watchdog::BootWatchdog& nodeWatchdog();
bool tasksHealthy(uint32_t senderHb, uint32_t ntpHb, uint32_t statusHb);

#endif // BASE_BOOT_WATCHDOG_H
