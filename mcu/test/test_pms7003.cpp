#include <PmsDutyCycle.h>
#include <gtest/gtest.h>

#include <array>
#include <cmath>
#include <cstdint>
#include <limits>

namespace {

void writeBeU16(uint8_t* dst, uint16_t val) {
    dst[0] = static_cast<uint8_t>((val >> 8) & 0xFFu);
    dst[1] = static_cast<uint8_t>(val & 0xFFu);
}

std::array<uint8_t, 32> makePmsDataFrame(uint16_t pm1Sp, uint16_t pm25Sp, uint16_t pm10Sp,
                                         uint16_t pm1Ae, uint16_t pm25Ae, uint16_t pm10Ae,
                                         uint8_t version, uint8_t errorCode,
                                         const std::array<uint16_t, 6>& counts = {}) {
    std::array<uint8_t, 32> frame{};
    frame[0] = 0x42u;
    frame[1] = 0x4Du;
    writeBeU16(&frame[2], 28u);
    writeBeU16(&frame[4], pm1Sp);
    writeBeU16(&frame[6], pm25Sp);
    writeBeU16(&frame[8], pm10Sp);
    writeBeU16(&frame[10], pm1Ae);
    writeBeU16(&frame[12], pm25Ae);
    writeBeU16(&frame[14], pm10Ae);
    for (size_t i = 0; i < counts.size(); ++i) {
        writeBeU16(&frame[16 + (i * 2u)], counts[i]);
    }
    frame[28] = version;
    frame[29] = errorCode;
    uint16_t sum = 0;
    for (size_t i = 0; i < 30; ++i) {
        sum = static_cast<uint16_t>(sum + frame[i]);
    }
    writeBeU16(&frame[30], sum);
    return frame;
}

pms7003::PmsConfig singleFrameConfig() {
    pms7003::PmsConfig cfg{};
    cfg.sampleFrames = 1u;
    return cfg;
}

std::array<uint8_t, 8> makePmsAckFrame(uint8_t cmd, uint8_t status) {
    std::array<uint8_t, 8> frame{};
    frame[0] = 0x42u;
    frame[1] = 0x4Du;
    writeBeU16(&frame[2], 4u);
    frame[4] = cmd;
    frame[5] = status;
    uint16_t sum = 0;
    for (size_t i = 0; i < 6; ++i) {
        sum = static_cast<uint16_t>(sum + frame[i]);
    }
    writeBeU16(&frame[6], sum);
    return frame;
}

} // namespace

TEST(PmsCodecTest, ParsesValidFrameWithDistinctSpAndAeValues) {
    const auto raw = makePmsDataFrame(11u, 22u, 33u, 14u, 27u, 41u, 0x91u, 0u);
    pms7003::PmsStreamParser parser;
    pms7003::PmsFrame frame{};

    bool gotFrame = false;
    for (size_t i = 0; i < raw.size(); ++i) {
        const bool ready = parser.feed(raw[i], frame);
        if (i + 1 < raw.size()) {
            EXPECT_FALSE(ready);
        } else {
            gotFrame = ready;
        }
    }

    ASSERT_TRUE(gotFrame);
    EXPECT_EQ(frame.pm1_0_sp, 11u);
    EXPECT_EQ(frame.pm2_5_sp, 22u);
    EXPECT_EQ(frame.pm10_0_sp, 33u);
    EXPECT_EQ(frame.pm1_0_ae, 14u);
    EXPECT_EQ(frame.pm2_5_ae, 27u);
    EXPECT_EQ(frame.pm10_0_ae, 41u);
    EXPECT_EQ(frame.version, 0x91u);
}

TEST(PmsCodecTest, RejectsChecksumMismatchAndIgnoresReservedByte29) {
    pms7003::PmsStreamParser parser;
    pms7003::PmsFrame frame{};

    auto badCsum = makePmsDataFrame(1u, 2u, 3u, 4u, 5u, 6u, 0x80u, 0u);
    badCsum[31] ^= 0x01u;
    for (const uint8_t b : badCsum) {
        EXPECT_FALSE(parser.feed(b, frame));
    }
    EXPECT_EQ(parser.checksumErrorCount(), 1u);

    const auto reservedByteFrame = makePmsDataFrame(1u, 2u, 3u, 4u, 5u, 6u, 0x80u, 0x02u);
    bool gotFrame = false;
    for (const uint8_t b : reservedByteFrame) {
        gotFrame = parser.feed(b, frame);
    }
    ASSERT_TRUE(gotFrame);
    EXPECT_EQ(frame.pm2_5_ae, 5u);
    EXPECT_EQ(parser.checksumErrorCount(), 1u);
}

TEST(PmsCodecTest, ResyncsAfterGarbageAndRepeatedStartByte) {
    const auto valid = makePmsDataFrame(5u, 12u, 18u, 6u, 15u, 21u, 0x77u, 0u);
    pms7003::PmsStreamParser parser;
    pms7003::PmsFrame frame{};

    const std::array<uint8_t, 6> prefix = {0x00u, 0xFFu, 0x42u, 0x11u, 0x42u, 0x42u};
    for (const uint8_t b : prefix) {
        EXPECT_FALSE(parser.feed(b, frame));
    }

    // Feed starting from byte 1 (0x4D) to exercise 0x42 0x42 0x4D resync.
    bool gotFrame = false;
    for (size_t i = 1; i < valid.size(); ++i) {
        gotFrame = parser.feed(valid[i], frame);
    }
    ASSERT_TRUE(gotFrame);
    EXPECT_EQ(frame.pm2_5_ae, 15u);
    EXPECT_EQ(frame.version, 0x77u);
}

TEST(PmsCodecTest, ResetDiscardsPartialFrame) {
    const auto valid = makePmsDataFrame(7u, 8u, 9u, 10u, 11u, 12u, 0x55u, 0u);
    pms7003::PmsStreamParser parser;
    pms7003::PmsFrame frame{};

    for (size_t i = 0; i < 10; ++i) {
        EXPECT_FALSE(parser.feed(valid[i], frame));
    }
    parser.reset();

    bool gotFrame = false;
    for (const uint8_t b : valid) {
        gotFrame = parser.feed(b, frame);
    }
    ASSERT_TRUE(gotFrame);
    EXPECT_EQ(frame.pm1_0_ae, 10u);
}

TEST(PmsCodecTest, SkipsAckFrameAndParsesFollowingDataFrame) {
    const auto ack = makePmsAckFrame(0xE1u, 0x01u);
    const auto data = makePmsDataFrame(3u, 6u, 9u, 4u, 7u, 10u, 0x66u, 0u);
    pms7003::PmsStreamParser parser;
    pms7003::PmsFrame frame{};

    for (const uint8_t b : ack) {
        EXPECT_FALSE(parser.feed(b, frame));
    }
    EXPECT_EQ(parser.ackCount(), 1u);

    bool gotFrame = false;
    for (const uint8_t b : data) {
        gotFrame = parser.feed(b, frame);
    }
    ASSERT_TRUE(gotFrame);
    EXPECT_EQ(frame.pm10_0_ae, 10u);
    EXPECT_EQ(parser.ackCount(), 1u);
    EXPECT_EQ(parser.checksumErrorCount(), 0u);
}

TEST(PmsCodecTest, RejectsPhysicallyInconsistentFrames) {
    pms7003::PmsStreamParser parser;
    pms7003::PmsFrame frame{};

    const auto badMass = makePmsDataFrame(1u, 2u, 3u, 15u, 10u, 20u, 0x91u, 0u);
    bool gotFrame = false;
    for (const uint8_t b : badMass) {
        gotFrame = parser.feed(b, frame);
    }
    EXPECT_FALSE(gotFrame);
    EXPECT_EQ(parser.sanityErrorCount(), 1u);

    const std::array<uint16_t, 6> badCounts = {100u, 120u, 50u, 20u, 5u, 1u};
    const auto badBins = makePmsDataFrame(1u, 2u, 3u, 5u, 10u, 15u, 0x91u, 0u, badCounts);
    for (const uint8_t b : badBins) {
        gotFrame = parser.feed(b, frame);
    }
    EXPECT_FALSE(gotFrame);
    EXPECT_EQ(parser.sanityErrorCount(), 2u);

    const std::array<uint16_t, 6> goodCounts = {500u, 200u, 80u, 20u, 5u, 1u};
    const auto good = makePmsDataFrame(1u, 2u, 3u, 5u, 10u, 15u, 0x91u, 0u, goodCounts);
    for (const uint8_t b : good) {
        gotFrame = parser.feed(b, frame);
    }
    ASSERT_TRUE(gotFrame);
    EXPECT_EQ(frame.rawGt0_3, 500u);
    EXPECT_EQ(frame.rawGt10_0, 1u);
    EXPECT_EQ(parser.sanityErrorCount(), 2u);
}

TEST(PmsDutyCycleTest, WarmupValidFrameSleepAnd30MinCycle) {
    pms7003::PmsDutyCycle dc(singleFrameConfig());
    dc.updateHumidity(50.0f, true);
    dc.begin(0u);
    EXPECT_EQ(dc.state(), pms7003::PmsState::WarmingUp);

    // Before 30s warmup completes, stays in WarmingUp.
    auto actions = dc.poll(29999u, nullptr, 0u);
    EXPECT_EQ(dc.state(), pms7003::PmsState::WarmingUp);
    EXPECT_FALSE(actions.flushRx);

    // At 30s, flushes RX and transitions to Reading.
    actions = dc.poll(30000u, nullptr, 0u);
    EXPECT_EQ(dc.state(), pms7003::PmsState::Reading);
    EXPECT_TRUE(actions.flushRx);

    // Valid frame transitions to Sleeping with pending report.
    const auto frame = makePmsDataFrame(1u, 2u, 3u, 10u, 20u, 30u, 0x91u, 0u);
    actions = dc.poll(30500u, frame.data(), frame.size());
    EXPECT_EQ(dc.state(), pms7003::PmsState::Sleeping);
    EXPECT_TRUE(actions.sendSleep);
    EXPECT_TRUE(actions.flushRx);
    EXPECT_FALSE(dc.timedOut());
    EXPECT_TRUE(dc.hasPendingReport(30500u));
    EXPECT_EQ(dc.latestFrame().pm2_5_ae, 20u);

    dc.markReportDelivered();
    EXPECT_FALSE(dc.hasPendingReport(30500u));

    // At 30 minutes (1800000 ms), wakes up and enters WarmingUp.
    actions = dc.poll(1799999u, nullptr, 0u);
    EXPECT_EQ(dc.state(), pms7003::PmsState::Sleeping);
    actions = dc.poll(1800000u, nullptr, 0u);
    EXPECT_EQ(dc.state(), pms7003::PmsState::WarmingUp);
    EXPECT_TRUE(actions.sendWakeUp);
    EXPECT_TRUE(actions.flushRx);
}

TEST(PmsDutyCycleTest, ReadTimeoutWithoutValidFrame) {
    pms7003::PmsDutyCycle dc;
    dc.updateHumidity(50.0f, true);
    dc.begin(0u);
    (void)dc.poll(30000u, nullptr, 0u);
    EXPECT_EQ(dc.state(), pms7003::PmsState::Reading);

    auto badCsum = makePmsDataFrame(1u, 2u, 3u, 4u, 5u, 6u, 0x80u, 0u);
    badCsum[31] ^= 0x01u;
    auto actions = dc.poll(31000u, badCsum.data(), badCsum.size());
    EXPECT_EQ(dc.state(), pms7003::PmsState::Reading);
    EXPECT_FALSE(actions.warnReadTimeout);

    actions = dc.poll(40000u, nullptr, 0u);
    EXPECT_EQ(dc.state(), pms7003::PmsState::Sleeping);
    EXPECT_TRUE(actions.warnReadTimeout);
    EXPECT_TRUE(actions.sendSleep);
    EXPECT_TRUE(actions.flushRx);
    EXPECT_TRUE(dc.timedOut());
    EXPECT_FALSE(dc.hasPendingReport(40000u));
}

TEST(PmsDutyCycleTest, StrayBytesDuringSleepRateLimitSleepRetry) {
    pms7003::PmsDutyCycle dc(singleFrameConfig());
    dc.updateHumidity(50.0f, true);
    dc.begin(0u);
    (void)dc.poll(30000u, nullptr, 0u);
    const auto frame = makePmsDataFrame(1u, 2u, 3u, 4u, 5u, 6u, 0x80u, 0u);
    (void)dc.poll(30500u, frame.data(), frame.size());
    EXPECT_EQ(dc.state(), pms7003::PmsState::Sleeping);

    const uint8_t stray = 0x42u;
    // Within 5s of entering sleep (lastSleepRetryMs == 30500), should not resend sleep.
    auto actions = dc.poll(32000u, &stray, 1u);
    EXPECT_FALSE(actions.sendSleep);
    EXPECT_FALSE(actions.warnActiveInSleep);

    // At >= 5s (35500), should warn and resend sleep.
    actions = dc.poll(35500u, &stray, 1u);
    EXPECT_TRUE(actions.sendSleep);
    EXPECT_TRUE(actions.warnActiveInSleep);
}

TEST(PmsDutyCycleTest, PendingReportExpiresAfterThirtyMinutes) {
    pms7003::PmsDutyCycle dc(singleFrameConfig());
    dc.updateHumidity(50.0f, true);
    dc.begin(0u);
    (void)dc.poll(30000u, nullptr, 0u);
    const auto frame = makePmsDataFrame(1u, 2u, 3u, 4u, 5u, 6u, 0x80u, 0u);
    (void)dc.poll(30500u, frame.data(), frame.size());

    EXPECT_TRUE(dc.hasPendingReport(30500u + 1799999u));
    EXPECT_FALSE(dc.hasPendingReport(30500u + 1800000u));
}

TEST(PmsDutyCycleTest, DisconnectedTimeoutBackoffAndRecoveryTo30MinCycle) {
    pms7003::PmsDutyCycle dc(singleFrameConfig());
    dc.updateHumidity(50.0f, true);
    dc.begin(0u);
    (void)dc.poll(30000u, nullptr, 0u);
    auto actions = dc.poll(40000u, nullptr, 0u);
    ASSERT_EQ(dc.state(), pms7003::PmsState::Sleeping);
    ASSERT_TRUE(dc.timedOut());
    ASSERT_TRUE(actions.warnReadTimeout);

    // First single transient timeout still retries at the normal 30-min interval.
    actions = dc.poll(1799999u, nullptr, 0u);
    EXPECT_EQ(dc.state(), pms7003::PmsState::Sleeping);
    EXPECT_FALSE(actions.sendWakeUp);

    actions = dc.poll(1800000u, nullptr, 0u);
    EXPECT_EQ(dc.state(), pms7003::PmsState::WarmingUp);
    EXPECT_TRUE(actions.sendWakeUp);

    // Second consecutive timeout enters 60-min disconnected backoff.
    (void)dc.poll(1830000u, nullptr, 0u);
    actions = dc.poll(1840000u, nullptr, 0u);
    ASSERT_EQ(dc.state(), pms7003::PmsState::Sleeping);
    ASSERT_TRUE(dc.timedOut());
    ASSERT_TRUE(actions.warnReadTimeout);

    actions = dc.poll(1800000u + 1800000u, nullptr, 0u);
    EXPECT_EQ(dc.state(), pms7003::PmsState::Sleeping);
    EXPECT_FALSE(actions.sendWakeUp);

    actions = dc.poll(1800000u + 3599999u, nullptr, 0u);
    EXPECT_EQ(dc.state(), pms7003::PmsState::Sleeping);
    EXPECT_FALSE(actions.sendWakeUp);

    actions = dc.poll(1800000u + 3600000u, nullptr, 0u);
    EXPECT_EQ(dc.state(), pms7003::PmsState::WarmingUp);
    EXPECT_TRUE(actions.sendWakeUp);

    // Valid frame after recovery clears consecutive timeouts and restores 30-min cycle.
    (void)dc.poll(5430000u, nullptr, 0u);
    const auto frame = makePmsDataFrame(1u, 2u, 3u, 11u, 22u, 33u, 0x91u, 0u);
    actions = dc.poll(5430500u, frame.data(), frame.size());
    EXPECT_EQ(dc.state(), pms7003::PmsState::Sleeping);
    EXPECT_FALSE(dc.timedOut());
    EXPECT_TRUE(dc.hasPendingReport(5430500u));

    actions = dc.poll(5400000u + 1799999u, nullptr, 0u);
    EXPECT_EQ(dc.state(), pms7003::PmsState::Sleeping);
    actions = dc.poll(5400000u + 1800000u, nullptr, 0u);
    EXPECT_EQ(dc.state(), pms7003::PmsState::WarmingUp);
    EXPECT_TRUE(actions.sendWakeUp);
}

TEST(PmsDutyCycleTest, WraparoundAcrossBackoffExpiryAndZeroSleepRetry) {
    // 30-min pending report expiry across uint32_t wraparound.
    pms7003::PmsDutyCycle expiryDc(singleFrameConfig());
    constexpr uint32_t kStartMs = 0xFFFF0000u;
    expiryDc.updateHumidity(50.0f, true);
    expiryDc.begin(kStartMs);
    (void)expiryDc.poll(kStartMs + 30000u, nullptr, 0u);
    const auto frame = makePmsDataFrame(1u, 2u, 3u, 10u, 20u, 30u, 0x91u, 0u);
    constexpr uint32_t kFrameMs = kStartMs + 30500u;
    (void)expiryDc.poll(kFrameMs, frame.data(), frame.size());
    ASSERT_TRUE(expiryDc.hasPendingReport(kFrameMs));
    EXPECT_TRUE(expiryDc.hasPendingReport(kFrameMs + 1799999u));
    EXPECT_FALSE(expiryDc.hasPendingReport(kFrameMs + 1800000u));

    // 60-min timeout backoff across uint32_t wraparound, with 2nd sleep entry right at nowMs == 0u.
    pms7003::PmsDutyCycle backoffDc;
    constexpr uint32_t kSecondCycleStartMs = 0xFFFF63C0u; // kSecondCycleStartMs + 40000u == 0u
    constexpr uint32_t kFirstCycleStartMs = kSecondCycleStartMs - 1800000u;
    backoffDc.updateHumidity(50.0f, true);
    backoffDc.begin(kFirstCycleStartMs);
    (void)backoffDc.poll(kFirstCycleStartMs + 30000u, nullptr, 0u);
    (void)backoffDc.poll(kFirstCycleStartMs + 40000u, nullptr, 0u);
    ASSERT_EQ(backoffDc.state(), pms7003::PmsState::Sleeping);

    // 1st timeout retries at 30 min -> starts 2nd cycle at kSecondCycleStartMs.
    auto actions = backoffDc.poll(kSecondCycleStartMs, nullptr, 0u);
    ASSERT_EQ(backoffDc.state(), pms7003::PmsState::WarmingUp);
    (void)backoffDc.poll(kSecondCycleStartMs + 30000u, nullptr, 0u);
    actions = backoffDc.poll(kSecondCycleStartMs + 40000u, nullptr, 0u);
    ASSERT_EQ(backoffDc.state(), pms7003::PmsState::Sleeping);
    ASSERT_TRUE(backoffDc.timedOut());
    ASSERT_TRUE(actions.warnReadTimeout);

    // Sleep entry occurred at wrapped nowMs == 0u; stray bytes within 5s must still be
    // rate-limited.
    const uint8_t stray = 0x42u;
    actions = backoffDc.poll(1000u, &stray, 1u);
    EXPECT_FALSE(actions.sendSleep);
    EXPECT_FALSE(actions.warnActiveInSleep);
    actions = backoffDc.poll(5000u, &stray, 1u);
    EXPECT_TRUE(actions.sendSleep);
    EXPECT_TRUE(actions.warnActiveInSleep);

    // Remains asleep past 30 min until 60 min elapses across wraparound.
    actions = backoffDc.poll(kSecondCycleStartMs + 1800000u, nullptr, 0u);
    EXPECT_EQ(backoffDc.state(), pms7003::PmsState::Sleeping);
    EXPECT_FALSE(actions.sendWakeUp);

    actions = backoffDc.poll(kSecondCycleStartMs + 3599999u, nullptr, 0u);
    EXPECT_EQ(backoffDc.state(), pms7003::PmsState::Sleeping);
    EXPECT_FALSE(actions.sendWakeUp);

    actions = backoffDc.poll(kSecondCycleStartMs + 3600000u, nullptr, 0u);
    EXPECT_EQ(backoffDc.state(), pms7003::PmsState::WarmingUp);
    EXPECT_TRUE(actions.sendWakeUp);
}

TEST(PmsDutyCycleTest, NextEventDelayAcrossStatesAndBackoff) {
    pms7003::PmsDutyCycle dc(singleFrameConfig());
    dc.updateHumidity(50.0f, true);
    dc.begin(0u);
    ASSERT_EQ(dc.state(), pms7003::PmsState::WarmingUp);
    EXPECT_EQ(dc.nextEventDelayMs(0u), 30000u);
    EXPECT_EQ(dc.nextEventDelayMs(29999u), 1u);
    EXPECT_EQ(dc.nextEventDelayMs(30000u), 0u);
    EXPECT_EQ(dc.nextEventDelayMs(30500u), 0u);

    (void)dc.poll(30000u, nullptr, 0u);
    ASSERT_EQ(dc.state(), pms7003::PmsState::Reading);
    EXPECT_EQ(dc.nextEventDelayMs(30000u), 50u);
    EXPECT_EQ(dc.nextEventDelayMs(39950u), 50u);
    EXPECT_EQ(dc.nextEventDelayMs(39975u), 25u);
    EXPECT_EQ(dc.nextEventDelayMs(40000u), 0u);
    EXPECT_EQ(dc.nextEventDelayMs(40050u), 0u);

    // Valid frame transitions to normal 30-min sleep.
    const auto frame = makePmsDataFrame(1u, 2u, 3u, 10u, 20u, 30u, 0x91u, 0u);
    (void)dc.poll(30500u, frame.data(), frame.size());
    ASSERT_EQ(dc.state(), pms7003::PmsState::Sleeping);
    EXPECT_EQ(dc.nextEventDelayMs(30500u), 1769500u);
    EXPECT_EQ(dc.nextEventDelayMs(1799999u), 1u);
    EXPECT_EQ(dc.nextEventDelayMs(1800000u), 0u);
    EXPECT_EQ(dc.nextEventDelayMs(1800500u), 0u);

    // First timeout still retries on normal 30-min cadence; second consecutive timeout enters
    // 60-min disconnected backoff.
    (void)dc.poll(1800000u, nullptr, 0u);
    (void)dc.poll(1830000u, nullptr, 0u);
    (void)dc.poll(1840000u, nullptr, 0u);
    ASSERT_EQ(dc.state(), pms7003::PmsState::Sleeping);
    ASSERT_TRUE(dc.timedOut());
    EXPECT_EQ(dc.nextEventDelayMs(1840000u), 1760000u);
    EXPECT_EQ(dc.nextEventDelayMs(3600000u), 0u);

    (void)dc.poll(3600000u, nullptr, 0u);
    (void)dc.poll(3630000u, nullptr, 0u);
    (void)dc.poll(3640000u, nullptr, 0u);
    ASSERT_EQ(dc.state(), pms7003::PmsState::Sleeping);
    ASSERT_TRUE(dc.timedOut());
    EXPECT_EQ(dc.nextEventDelayMs(3640000u), 3560000u);
    EXPECT_EQ(dc.nextEventDelayMs(5400000u), 1800000u);
    EXPECT_EQ(dc.nextEventDelayMs(7199999u), 1u);
    EXPECT_EQ(dc.nextEventDelayMs(7200000u), 0u);
}

TEST(PmsDutyCycleTest, NextEventDelayAcrossUint32Wraparound) {
    pms7003::PmsDutyCycle dc;
    constexpr uint32_t kStartMs = 0xFFFF8AD0u; // kStartMs + 30000u == 0u
    constexpr uint32_t kFirstCycleStartMs = kStartMs - 1800000u;
    dc.updateHumidity(50.0f, true);
    dc.begin(kFirstCycleStartMs);
    (void)dc.poll(kFirstCycleStartMs + 30000u, nullptr, 0u);
    (void)dc.poll(kFirstCycleStartMs + 40000u, nullptr, 0u);
    ASSERT_EQ(dc.state(), pms7003::PmsState::Sleeping);
    EXPECT_EQ(dc.nextEventDelayMs(kStartMs), 0u);

    // Second cycle begins at kStartMs and wraps across UINT32_MAX during warmup.
    (void)dc.poll(kStartMs, nullptr, 0u);
    ASSERT_EQ(dc.state(), pms7003::PmsState::WarmingUp);
    EXPECT_EQ(dc.nextEventDelayMs(kStartMs + 10000u), 20000u);
    EXPECT_EQ(dc.nextEventDelayMs(0u), 0u);

    (void)dc.poll(0u, nullptr, 0u);
    ASSERT_EQ(dc.state(), pms7003::PmsState::Reading);
    EXPECT_EQ(dc.nextEventDelayMs(9970u), 30u);
    EXPECT_EQ(dc.nextEventDelayMs(10000u), 0u);

    // Second consecutive timeout at 10000u enters 60-min backoff relative to cycleStartMs_ ==
    // kStartMs.
    (void)dc.poll(10000u, nullptr, 0u);
    ASSERT_EQ(dc.state(), pms7003::PmsState::Sleeping);
    ASSERT_TRUE(dc.timedOut());
    EXPECT_EQ(dc.nextEventDelayMs(10000u), 3560000u);
    EXPECT_EQ(dc.nextEventDelayMs(kStartMs + 3599999u), 1u);
    EXPECT_EQ(dc.nextEventDelayMs(kStartMs + 3600000u), 0u);
}

TEST(PmsDutyCycleTest, HumidityFailClosedByDefaultAndOnInvalidOrNan) {
    pms7003::PmsDutyCycle dc;
    EXPECT_TRUE(dc.humidityInhibited());
    dc.begin(0u);
    EXPECT_EQ(dc.state(), pms7003::PmsState::Sleeping);
    EXPECT_EQ(dc.nextEventDelayMs(0u), 0u);

    // First poll sends sleep to stop the power-on active fan.
    auto actions = dc.poll(0u, nullptr, 0u);
    EXPECT_TRUE(actions.sendSleep);
    EXPECT_TRUE(actions.flushRx);
    EXPECT_FALSE(actions.sendWakeUp);
    EXPECT_EQ(dc.state(), pms7003::PmsState::Sleeping);
    EXPECT_EQ(dc.nextEventDelayMs(0u), 1800000u);

    // Remains sleeping past 30 min while humidity is unknown.
    actions = dc.poll(1800000u, nullptr, 0u);
    EXPECT_FALSE(actions.sendWakeUp);
    EXPECT_EQ(dc.state(), pms7003::PmsState::Sleeping);
    EXPECT_EQ(dc.nextEventDelayMs(1800000u), 1800000u);
    EXPECT_FALSE(dc.timedOut());

    // Valid reading < 88% uninhibits and wakes immediately since it has never woken.
    dc.updateHumidity(87.9f, true);
    EXPECT_FALSE(dc.humidityInhibited());
    EXPECT_EQ(dc.nextEventDelayMs(1900000u), 0u);
    actions = dc.poll(1900000u, nullptr, 0u);
    EXPECT_TRUE(actions.sendWakeUp);
    EXPECT_EQ(dc.state(), pms7003::PmsState::WarmingUp);

    // Invalid reading during warmup fails closed and sleeps cleanly without fault flags.
    dc.updateHumidity(50.0f, false);
    EXPECT_TRUE(dc.humidityInhibited());
    EXPECT_EQ(dc.nextEventDelayMs(1905000u), 0u);
    actions = dc.poll(1905000u, nullptr, 0u);
    EXPECT_TRUE(actions.sendSleep);
    EXPECT_TRUE(actions.flushRx);
    EXPECT_EQ(dc.state(), pms7003::PmsState::Sleeping);
    EXPECT_FALSE(dc.timedOut());

    // Resume then NaN reading also fails closed and needs consecutive dry readings.
    for (uint8_t i = 0; i < 4u; ++i) {
        dc.updateHumidity(70.0f, true);
        EXPECT_TRUE(dc.humidityInhibited());
    }
    dc.updateHumidity(70.0f, true);
    EXPECT_FALSE(dc.humidityInhibited());
    dc.updateHumidity(std::numeric_limits<float>::quiet_NaN(), true);
    EXPECT_TRUE(dc.humidityInhibited());
}

TEST(PmsDutyCycleTest, HumidityHysteresisStopAt92ResumeBelow88) {
    pms7003::PmsDutyCycle dc;

    // Starts fail-closed; 88.0% does NOT resume (< 88% required).
    dc.updateHumidity(88.0f, true);
    EXPECT_TRUE(dc.humidityInhibited());

    // First dry boot reading resumes immediately without waiting for dwell.
    dc.updateHumidity(87.9f, true);
    EXPECT_FALSE(dc.humidityInhibited());

    // Once running, stays uninhibited through 91.9%, stops at 92.0%.
    dc.updateHumidity(88.0f, true);
    EXPECT_FALSE(dc.humidityInhibited());
    dc.updateHumidity(91.9f, true);
    EXPECT_FALSE(dc.humidityInhibited());
    dc.updateHumidity(92.0f, true);
    EXPECT_TRUE(dc.humidityInhibited());

    // Once inhibited, requires 5 consecutive readings < 88%; any >= 88% resets streak.
    dc.updateHumidity(91.9f, true);
    EXPECT_TRUE(dc.humidityInhibited());
    dc.updateHumidity(88.0f, true);
    EXPECT_TRUE(dc.humidityInhibited());
    for (uint8_t i = 0; i < 4u; ++i) {
        dc.updateHumidity(87.9f, true);
        EXPECT_TRUE(dc.humidityInhibited());
    }
    dc.updateHumidity(88.0f, true);
    EXPECT_TRUE(dc.humidityInhibited());
    for (uint8_t i = 0; i < 4u; ++i) {
        dc.updateHumidity(87.9f, true);
        EXPECT_TRUE(dc.humidityInhibited());
    }
    dc.updateHumidity(87.9f, true);
    EXPECT_FALSE(dc.humidityInhibited());
}

TEST(PmsDutyCycleTest, HumidityInhibitAbortsReadingAndSkipsScheduledWake) {
    pms7003::PmsDutyCycle dc;
    dc.updateHumidity(60.0f, true);
    dc.begin(0u);
    (void)dc.poll(30000u, nullptr, 0u);
    ASSERT_EQ(dc.state(), pms7003::PmsState::Reading);

    // Humidity spikes >= 92% during Reading: aborts to Sleeping without timeout/error.
    dc.updateHumidity(92.5f, true);
    EXPECT_EQ(dc.nextEventDelayMs(32000u), 0u);
    auto actions = dc.poll(32000u, nullptr, 0u);
    EXPECT_TRUE(actions.sendSleep);
    EXPECT_TRUE(actions.flushRx);
    EXPECT_EQ(dc.state(), pms7003::PmsState::Sleeping);
    EXPECT_FALSE(dc.timedOut());

    // Scheduled 30-min wake is skipped while inhibited.
    actions = dc.poll(1800000u, nullptr, 0u);
    EXPECT_FALSE(actions.sendWakeUp);
    EXPECT_EQ(dc.state(), pms7003::PmsState::Sleeping);
    EXPECT_EQ(dc.nextEventDelayMs(1800000u), 1800000u);

    // Requires 5 consecutive dry readings before waking immediately after the missed wake.
    for (uint8_t i = 0; i < 4u; ++i) {
        dc.updateHumidity(85.0f, true);
        EXPECT_TRUE(dc.humidityInhibited());
    }
    dc.updateHumidity(85.0f, true);
    EXPECT_EQ(dc.nextEventDelayMs(2400000u), 0u);
    actions = dc.poll(2400000u, nullptr, 0u);
    EXPECT_TRUE(actions.sendWakeUp);
    EXPECT_EQ(dc.state(), pms7003::PmsState::WarmingUp);
}

TEST(PmsDutyCycleTest, MultiFrameMedianRejectsSpikeAndFinalizesPartialOnTimeout) {
    pms7003::PmsDutyCycle dc;
    dc.updateHumidity(50.0f, true);
    dc.begin(0u);
    (void)dc.poll(30000u, nullptr, 0u);
    ASSERT_EQ(dc.state(), pms7003::PmsState::Reading);

    const std::array<uint16_t, 5> pm25Samples = {10u, 12u, 250u, 11u, 13u};
    pms7003::PmsActions actions{};
    for (size_t i = 0; i < pm25Samples.size(); ++i) {
        const uint16_t pm25 = pm25Samples[i];
        const auto frame = makePmsDataFrame(1u, 2u, 3u, 5u, pm25, pm25 + 5u, 0x91u, 0u);
        actions = dc.poll(30500u + static_cast<uint32_t>(i * 500u), frame.data(), frame.size());
        if (i + 1u < pm25Samples.size()) {
            EXPECT_EQ(dc.state(), pms7003::PmsState::Reading);
            EXPECT_FALSE(actions.sendSleep);
        }
    }
    ASSERT_EQ(dc.state(), pms7003::PmsState::Sleeping);
    EXPECT_TRUE(actions.sendSleep);
    EXPECT_FALSE(dc.timedOut());
    EXPECT_TRUE(dc.hasPendingReport(32500u));
    EXPECT_EQ(dc.latestFrame().pm2_5_ae, 12u);
    EXPECT_EQ(dc.latestFrame().pm10_0_ae, 17u);
    dc.markReportDelivered();

    // Next cycle receives only 2 valid frames before readTimeoutMs -> uses rounded mean median.
    (void)dc.poll(1800000u, nullptr, 0u);
    (void)dc.poll(1830000u, nullptr, 0u);
    const auto f1 = makePmsDataFrame(1u, 2u, 3u, 5u, 10u, 20u, 0x91u, 0u);
    const auto f2 = makePmsDataFrame(1u, 2u, 3u, 5u, 15u, 24u, 0x91u, 0u);
    (void)dc.poll(1831000u, f1.data(), f1.size());
    (void)dc.poll(1832000u, f2.data(), f2.size());
    actions = dc.poll(1840000u, nullptr, 0u);
    ASSERT_EQ(dc.state(), pms7003::PmsState::Sleeping);
    EXPECT_FALSE(actions.warnReadTimeout);
    EXPECT_FALSE(dc.timedOut());
    EXPECT_TRUE(dc.hasPendingReport(1840000u));
    EXPECT_EQ(dc.latestFrame().pm2_5_ae, 13u);
    EXPECT_EQ(dc.latestFrame().pm10_0_ae, 22u);
}
