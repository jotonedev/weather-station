#ifndef POLL_SCHEDULE_H
#define POLL_SCHEDULE_H

#include <cstdint>

namespace poll_schedule {

inline bool isDue(uint32_t nowMs, uint32_t nextDueMs) {
    return static_cast<int32_t>(nowMs - nextDueMs) >= 0;
}

inline bool isOverdueBy(uint32_t nowMs, uint32_t nextDueMs, uint32_t maxOverdueMs) {
    const int32_t diff = static_cast<int32_t>(nowMs - nextDueMs);
    return diff >= 0 && static_cast<uint32_t>(diff) >= maxOverdueMs;
}

inline uint32_t remainingMs(uint32_t nowMs, uint32_t nextDueMs) {
    const int32_t diff = static_cast<int32_t>(nextDueMs - nowMs);
    return (diff > 0) ? static_cast<uint32_t>(diff) : 0u;
}

inline uint32_t advanceDeadline(uint32_t prevDueMs, uint32_t periodMs, uint32_t nowMs) {
    // Guard against zero-period callers so a deadline always advances and never spins.
    const uint32_t safePeriodMs = (periodMs > 0u) ? periodMs : 1u;
    uint32_t nextDue = prevDueMs + safePeriodMs;
    if (isDue(nowMs, nextDue)) {
        nextDue = nowMs + safePeriodMs;
    }
    return nextDue;
}

inline uint32_t alignToIdleGrid(uint32_t anchorDueMs, uint32_t periodMs, uint32_t gridStepMs) {
    if (periodMs <= gridStepMs) {
        return anchorDueMs;
    }
    return anchorDueMs + (periodMs - gridStepMs);
}

struct RecoveryGate {
    uint8_t consecutiveFailures = 0;
    bool hasRecovered = false;
    uint32_t lastRecoveryMs = 0;

    bool recordPoll(bool failed, uint32_t nowMs, uint8_t threshold, uint32_t cooldownMs) {
        if (!failed) {
            consecutiveFailures = 0;
            return false;
        }
        const uint8_t effectiveThreshold = (threshold > 0u) ? threshold : 1u;
        if (consecutiveFailures < effectiveThreshold) {
            consecutiveFailures++;
        }
        if (consecutiveFailures < effectiveThreshold) {
            return false;
        }
        if (hasRecovered && (nowMs - lastRecoveryMs) < cooldownMs) {
            return false;
        }
        consecutiveFailures = 0;
        hasRecovered = true;
        lastRecoveryMs = nowMs;
        return true;
    }
};

} // namespace poll_schedule

#endif // POLL_SCHEDULE_H
