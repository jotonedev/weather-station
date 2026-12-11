#ifndef BOOT_WATCHDOG_LOGIC_H
#define BOOT_WATCHDOG_LOGIC_H

#include <cstddef>
#include <cstdint>

namespace boot_watchdog {

struct TaskHeartbeat {
    const char* name = nullptr;
    const char* errorTag = nullptr;
    uint32_t lastHeartbeatMs = 0;
    uint32_t timeoutMs = 0;
};

struct BootLoadResult {
    uint32_t bootCount = 0;
    uint8_t resetReason = 0;
    bool crashLoop = false;
};

struct HeartbeatCheckResult {
    bool allHealthy = true;
    bool newlyStalled = false;
    const char* stalledTaskName = nullptr;
    const char* stalledErrorTag = nullptr;
};

class BootCounterState {
  public:
    BootLoadResult load(uint32_t persistedBoots, uint8_t resetReason, uint32_t crashThreshold);
    bool tryMarkHealthy();

    uint32_t bootCount() const { return bootCount_; }
    uint8_t lastResetReason() const { return lastResetReason_; }

  private:
    uint32_t bootCount_ = 0;
    uint8_t lastResetReason_ = 0;
    bool healthyMarked_ = false;
};

class HeartbeatMonitor {
  public:
    HeartbeatCheckResult check(uint32_t nowMs, uint32_t timeoutMs, const TaskHeartbeat* tasks,
                               size_t count);

  private:
    bool stallLogged_ = false;
};

} // namespace boot_watchdog

#endif // BOOT_WATCHDOG_LOGIC_H
