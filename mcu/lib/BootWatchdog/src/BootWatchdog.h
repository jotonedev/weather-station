#ifndef BOOT_WATCHDOG_H
#define BOOT_WATCHDOG_H

#ifdef ARDUINO

#include <cstddef>
#include <cstdint>

#include "BootWatchdogLogic.h"

namespace boot_watchdog {

struct BootWatchdogConfig {
    const char* nvsNamespace = nullptr;
    const char* keyBoots = nullptr;
    const char* keyLastErr = nullptr;
    uint32_t watchdogTimeoutMs = 0;
    uint32_t crashThreshold = 0;
};

class BootWatchdog {
  public:
    explicit BootWatchdog(const BootWatchdogConfig& config);

    void setupWatchdog();
    void loadBootCounter();
    void markHealthyBoot();
    void storeLastError(const char* tag);

    uint32_t bootCount() const { return bootState_.bootCount(); }
    uint8_t lastResetReason() const { return bootState_.lastResetReason(); }
    bool tasksHealthy(const TaskHeartbeat* tasks, size_t count);

  private:
    BootWatchdogConfig config_;
    BootCounterState bootState_;
    HeartbeatMonitor heartbeatMonitor_;
};

} // namespace boot_watchdog

#endif // ARDUINO

#endif // BOOT_WATCHDOG_H
