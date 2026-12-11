#ifndef CONTROL_NODE_BOOT_WATCHDOG_H
#define CONTROL_NODE_BOOT_WATCHDOG_H

#include <BootWatchdog.h>
#include <cstdint>

void setupPowerManagement();
bool isPowerManagementOk();
void setLightSleepInhibited(bool inhibit);
boot_watchdog::BootWatchdog& nodeWatchdog();
bool tasksHealthy(uint32_t anemoHb, uint32_t vaneHb, uint32_t rainHb);
void sleepWithWatchdog(uint32_t waitMs);

#endif // CONTROL_NODE_BOOT_WATCHDOG_H
