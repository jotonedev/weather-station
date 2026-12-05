#ifndef CONTROL_NODE_BOOT_WATCHDOG_H
#define CONTROL_NODE_BOOT_WATCHDOG_H

#include <BootWatchdog.h>
#include <cstdint>

void setupPowerManagement();
boot_watchdog::BootWatchdog& nodeWatchdog();
bool tasksHealthy(uint32_t anemoHb, uint32_t vaneHb, uint32_t rainHb);

#endif // CONTROL_NODE_BOOT_WATCHDOG_H
