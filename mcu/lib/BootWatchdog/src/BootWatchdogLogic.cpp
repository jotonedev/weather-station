#include "BootWatchdogLogic.h"

namespace boot_watchdog {

BootLoadResult BootCounterState::load(uint32_t persistedBoots, uint8_t resetReason,
                                      uint32_t crashThreshold) {
    bootCount_ = persistedBoots + 1u;
    lastResetReason_ = resetReason;
    healthyMarked_ = false;
    return {
        .bootCount = bootCount_,
        .resetReason = lastResetReason_,
        .crashLoop = bootCount_ > crashThreshold,
    };
}

bool BootCounterState::tryMarkHealthy() {
    if (healthyMarked_) {
        return false;
    }
    healthyMarked_ = true;
    return true;
}

HeartbeatCheckResult HeartbeatMonitor::check(uint32_t nowMs, uint32_t timeoutMs,
                                             const TaskHeartbeat* tasks, size_t count) {
    HeartbeatCheckResult result;
    if (tasks == nullptr) {
        stallLogged_ = false;
        return result;
    }

    for (size_t i = 0; i < count; ++i) {
        const uint32_t effectiveTimeoutMs =
            (tasks[i].timeoutMs > 0u) ? tasks[i].timeoutMs : timeoutMs;
        const auto timeoutSigned = static_cast<int32_t>(effectiveTimeoutMs);
        const auto elapsed = static_cast<int32_t>(nowMs - tasks[i].lastHeartbeatMs);
        if (elapsed > timeoutSigned) {
            result.allHealthy = false;
            result.stalledTaskName = tasks[i].name;
            result.stalledErrorTag = tasks[i].errorTag;
            if (!stallLogged_) {
                result.newlyStalled = true;
                stallLogged_ = true;
            }
            return result;
        }
    }

    stallLogged_ = false;
    return result;
}

} // namespace boot_watchdog
