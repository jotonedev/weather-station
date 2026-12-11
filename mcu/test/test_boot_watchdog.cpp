#include <gtest/gtest.h>

#include <cstdint>

#include "BootWatchdogLogic.h"

TEST(BootWatchdog, BootCounterIncrementCrashLoopAndHealthyReset) {
    boot_watchdog::BootCounterState state;

    const auto boot1 = state.load(0, 1, 4);
    EXPECT_EQ(boot1.bootCount, 1u);
    EXPECT_EQ(boot1.resetReason, 1u);
    EXPECT_FALSE(boot1.crashLoop);
    EXPECT_EQ(state.bootCount(), 1u);
    EXPECT_EQ(state.lastResetReason(), 1u);

    // Threshold boundary: 4 is not a crash loop, 5 is.
    const auto boot4 = state.load(3, 7, 4);
    EXPECT_EQ(boot4.bootCount, 4u);
    EXPECT_FALSE(boot4.crashLoop);

    const auto boot5 = state.load(4, 7, 4);
    EXPECT_EQ(boot5.bootCount, 5u);
    EXPECT_EQ(boot5.resetReason, 7u);
    EXPECT_TRUE(boot5.crashLoop);

    // tryMarkHealthy() triggers an NVS clear once per boot until load() resets it.
    EXPECT_TRUE(state.tryMarkHealthy());
    EXPECT_FALSE(state.tryMarkHealthy());

    state.load(0, 1, 4);
    EXPECT_TRUE(state.tryMarkHealthy());
}

TEST(BootWatchdog, HeartbeatMonitorStallLatchRecoveryAndWraparound) {
    boot_watchdog::HeartbeatMonitor monitor;

    boot_watchdog::TaskHeartbeat tasks[2] = {
        {.name = "OutboxSender", .errorTag = "sender_wdt", .lastHeartbeatMs = 1000},
        {.name = "NtpSync", .errorTag = "ntp_wdt", .lastHeartbeatMs = 1000},
    };

    // Exact timeout boundary is still healthy.
    const auto atBoundary = monitor.check(11000, 10000, tasks, 2);
    EXPECT_TRUE(atBoundary.allHealthy);
    EXPECT_FALSE(atBoundary.newlyStalled);

    // One ms past timeout reports the first stalled task and latches stallLogged.
    tasks[1].lastHeartbeatMs = 10000;
    const auto firstStall = monitor.check(11001, 10000, tasks, 2);
    EXPECT_FALSE(firstStall.allHealthy);
    EXPECT_TRUE(firstStall.newlyStalled);
    EXPECT_STREQ(firstStall.stalledTaskName, "OutboxSender");
    EXPECT_STREQ(firstStall.stalledErrorTag, "sender_wdt");

    const auto repeatStall = monitor.check(12000, 10000, tasks, 2);
    EXPECT_FALSE(repeatStall.allHealthy);
    EXPECT_FALSE(repeatStall.newlyStalled);

    // Recovery clears the stall latch so a subsequent stall triggers newlyStalled again.
    tasks[0].lastHeartbeatMs = 12000;
    tasks[1].lastHeartbeatMs = 12000;
    const auto recovered = monitor.check(12500, 10000, tasks, 2);
    EXPECT_TRUE(recovered.allHealthy);
    EXPECT_FALSE(recovered.newlyStalled);

    const auto secondStall = monitor.check(22000, 10000, tasks, 2);
    EXPECT_TRUE(secondStall.allHealthy);
    const auto secondStallPast = monitor.check(22001, 10000, tasks, 2);
    EXPECT_FALSE(secondStallPast.allHealthy);
    EXPECT_TRUE(secondStallPast.newlyStalled);

    // uint32_t millis() wraparound: 0xFFFFFF00 -> 0x00000100 is 512 ms elapsed.
    tasks[0].lastHeartbeatMs = 0xFFFFFF00u;
    tasks[1].lastHeartbeatMs = 0xFFFFFF00u;
    const auto wrappedHealthy = monitor.check(0x00000100u, 10000, tasks, 2);
    EXPECT_TRUE(wrappedHealthy.allHealthy);

    // 0xFFFFFF00 -> 0x00002710 is 10256 ms elapsed (> 10000 ms).
    const auto wrappedStalled = monitor.check(0x00002710u, 10000, tasks, 2);
    EXPECT_FALSE(wrappedStalled.allHealthy);
    EXPECT_TRUE(wrappedStalled.newlyStalled);

    // Null or empty task list is healthy.
    EXPECT_TRUE(monitor.check(0, 10000, nullptr, 0).allHealthy);
}

TEST(BootWatchdog, HeartbeatMonitorPerTaskTimeoutOverride) {
    boot_watchdog::HeartbeatMonitor monitor;

    boot_watchdog::TaskHeartbeat tasks[2] = {
        {.name = "Anemometer", .errorTag = "anemo_wdt", .lastHeartbeatMs = 1000},
        {.name = "WindVane", .errorTag = "vane_wdt", .lastHeartbeatMs = 1000, .timeoutMs = 75000},
    };

    // At 61000 ms, WindVane (60 s since last heartbeat) stays healthy under its 75 s override
    // as long as Anemometer stays within the default 10 s timeout.
    tasks[0].lastHeartbeatMs = 55000;
    EXPECT_TRUE(monitor.check(61000, 10000, tasks, 2).allHealthy);

    // Exact 75 s boundary for WindVane is healthy; 1 ms past trips vane_wdt.
    tasks[0].lastHeartbeatMs = 75000;
    EXPECT_TRUE(monitor.check(76000, 10000, tasks, 2).allHealthy);

    const auto vaneStall = monitor.check(76001, 10000, tasks, 2);
    EXPECT_FALSE(vaneStall.allHealthy);
    EXPECT_TRUE(vaneStall.newlyStalled);
    EXPECT_STREQ(vaneStall.stalledTaskName, "WindVane");
    EXPECT_STREQ(vaneStall.stalledErrorTag, "vane_wdt");

    // Once WindVane refreshes, a healthy check clears the stall latch; Anemometer still enforces
    // the 10 s default timeout.
    tasks[1].lastHeartbeatMs = 80000;
    EXPECT_TRUE(monitor.check(80000, 10000, tasks, 2).allHealthy);
    const auto anemoStall = monitor.check(85001, 10000, tasks, 2);
    EXPECT_FALSE(anemoStall.allHealthy);
    EXPECT_TRUE(anemoStall.newlyStalled);
    EXPECT_STREQ(anemoStall.stalledTaskName, "Anemometer");
    EXPECT_STREQ(anemoStall.stalledErrorTag, "anemo_wdt");
}
