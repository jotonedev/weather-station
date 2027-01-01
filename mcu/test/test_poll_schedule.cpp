#include <gtest/gtest.h>

#include <cstdint>

#include "PollSchedule.h"

TEST(PollSchedule, IsDueAndRemainingAcrossWraparound) {
    EXPECT_FALSE(poll_schedule::isDue(99u, 100u));
    EXPECT_TRUE(poll_schedule::isDue(100u, 100u));
    EXPECT_TRUE(poll_schedule::isDue(105u, 100u));

    EXPECT_EQ(poll_schedule::remainingMs(90u, 100u), 10u);
    EXPECT_EQ(poll_schedule::remainingMs(100u, 100u), 0u);
    EXPECT_EQ(poll_schedule::remainingMs(120u, 100u), 0u);

    // Wraparound: deadline at 0x00000010, now just before rollover at 0xFFFFFFF0.
    constexpr uint32_t kNearMax = 0xFFFFFFF0u;
    constexpr uint32_t kWrappedDue = 0x00000010u;
    EXPECT_FALSE(poll_schedule::isDue(kNearMax, kWrappedDue));
    EXPECT_EQ(poll_schedule::remainingMs(kNearMax, kWrappedDue), 32u);

    // Past wrapped deadline.
    EXPECT_TRUE(poll_schedule::isDue(0x00000020u, kWrappedDue));
    EXPECT_EQ(poll_schedule::remainingMs(0x00000020u, kWrappedDue), 0u);

    // Overdue threshold check including future deadlines, zero threshold, large threshold, and
    // wraparound across UINT32_MAX.
    EXPECT_FALSE(poll_schedule::isOverdueBy(99u, 100u, 1000u));
    EXPECT_FALSE(poll_schedule::isOverdueBy(kNearMax, kWrappedDue, 1000u));
    EXPECT_FALSE(poll_schedule::isOverdueBy(99u, 100u, 0u));
    EXPECT_TRUE(poll_schedule::isOverdueBy(100u, 100u, 0u));
    EXPECT_FALSE(poll_schedule::isOverdueBy(1099u, 100u, 1000u));
    EXPECT_TRUE(poll_schedule::isOverdueBy(1100u, 100u, 1000u));
    EXPECT_FALSE(poll_schedule::isOverdueBy(0x000003DFu, 0xFFFFFFF8u, 1000u));
    EXPECT_TRUE(poll_schedule::isOverdueBy(0x000003E0u, 0xFFFFFFF8u, 1000u));
    EXPECT_FALSE(poll_schedule::isOverdueBy(99u, 100u, 0x80000000u));
    EXPECT_FALSE(poll_schedule::isOverdueBy(1000u, 100u, 0x80000000u));
}

TEST(PollSchedule, AdvanceDeadlineHandlesCatchUpZeroPeriodAndWraparound) {
    // Normal step without overrun.
    EXPECT_EQ(poll_schedule::advanceDeadline(1000u, 160u, 1005u), 1160u);

    // Overrun beyond next deadline snaps forward from nowMs so scheduler cannot spin.
    EXPECT_EQ(poll_schedule::advanceDeadline(1000u, 10u, 1025u), 1035u);

    // Zero period is clamped to 1 ms so deadline strictly advances.
    EXPECT_EQ(poll_schedule::advanceDeadline(1000u, 0u, 1000u), 1001u);

    // Wraparound across UINT32_MAX.
    constexpr uint32_t kPrev = 0xFFFFFFB0u;
    constexpr uint32_t kNow = 0xFFFFFFC0u;
    const uint32_t next = poll_schedule::advanceDeadline(kPrev, 160u, kNow);
    EXPECT_EQ(next, kPrev + 160u);
    EXPECT_FALSE(poll_schedule::isDue(kNow, next));
    EXPECT_EQ(poll_schedule::remainingMs(kNow, next), 144u);
}

TEST(PollSchedule, AlignToIdleGridLocksMultiplesToAnchor) {
    // RainMeter 640 ms aligned to Anemometer 160 ms grid anchor (anchor = T + 160).
    constexpr uint32_t kAnchor = 1000u + 160u;
    EXPECT_EQ(poll_schedule::alignToIdleGrid(kAnchor, 640u, 160u), 1640u);

    // WindVane 60000 ms aligned to Anemometer 160 ms grid anchor.
    EXPECT_EQ(poll_schedule::alignToIdleGrid(kAnchor, 60000u, 160u), 61000u);

    // Period <= grid step returns anchor directly.
    EXPECT_EQ(poll_schedule::alignToIdleGrid(kAnchor, 160u, 160u), kAnchor);
    EXPECT_EQ(poll_schedule::alignToIdleGrid(kAnchor, 80u, 160u), kAnchor);

    // Wraparound alignment.
    constexpr uint32_t kWrapAnchor = 0xFFFFFF80u;
    EXPECT_EQ(poll_schedule::alignToIdleGrid(kWrapAnchor, 640u, 160u), kWrapAnchor + 480u);
}

TEST(PollSchedule, RecoveryGateTriggersAfterThresholdAndRespectsCooldown) {
    poll_schedule::RecoveryGate gate;

    // First two failures stay below threshold=3.
    EXPECT_FALSE(gate.recordPoll(true, 1000u, 3u, 10000u));
    EXPECT_FALSE(gate.recordPoll(true, 1020u, 3u, 10000u));
    // Healthy poll resets consecutive failure count.
    EXPECT_FALSE(gate.recordPoll(false, 1040u, 3u, 10000u));
    EXPECT_FALSE(gate.recordPoll(true, 1060u, 3u, 10000u));
    EXPECT_FALSE(gate.recordPoll(true, 1080u, 3u, 10000u));
    // Third consecutive failure triggers recovery.
    EXPECT_TRUE(gate.recordPoll(true, 1100u, 3u, 10000u));

    // Failures during cooldown saturate without re-triggering.
    EXPECT_FALSE(gate.recordPoll(true, 2000u, 3u, 10000u));
    EXPECT_FALSE(gate.recordPoll(true, 3000u, 3u, 10000u));
    EXPECT_FALSE(gate.recordPoll(true, 11099u, 3u, 10000u));

    // Once cooldown expires, next failure triggers recovery immediately.
    EXPECT_TRUE(gate.recordPoll(true, 11100u, 3u, 10000u));

    // Wraparound across UINT32_MAX respects cooldown.
    gate.lastRecoveryMs = 0xFFFFFF00u;
    EXPECT_FALSE(gate.recordPoll(true, 0x00000100u, 1u, 10000u));
    EXPECT_TRUE(gate.recordPoll(true, 0x00002700u, 1u, 10000u));
}
