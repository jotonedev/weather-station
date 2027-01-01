#include <Aht20Codec.h>
#include <gtest/gtest.h>

#include <array>
#include <cstdint>

namespace {

std::array<uint8_t, 7> makeAht20Frame(uint8_t status, uint32_t rawH, uint32_t rawT) {
    std::array<uint8_t, 7> frame{};
    frame[0] = status;
    frame[1] = static_cast<uint8_t>((rawH >> 12) & 0xFFu);
    frame[2] = static_cast<uint8_t>((rawH >> 4) & 0xFFu);
    frame[3] = static_cast<uint8_t>(((rawH & 0x0Fu) << 4) | ((rawT >> 16) & 0x0Fu));
    frame[4] = static_cast<uint8_t>((rawT >> 8) & 0xFFu);
    frame[5] = static_cast<uint8_t>(rawT & 0xFFu);
    frame[6] = aht20::aht20Crc8(frame.data(), 6);
    return frame;
}

} // namespace

TEST(Aht20CodecTest, DecodesValidFrameAndVerifiesCrc) {
    // 50% RH = 524288 (0x80000), 25.0 C = 393216 (0x60000).
    const auto frame = makeAht20Frame(0x18u, 0x80000u, 0x60000u);
    aht20::Aht20Reading out{};
    ASSERT_TRUE(aht20::decodeAht20Frame(frame.data(), out));
    EXPECT_NEAR(out.humidityPct, 50.0f, 0.01f);
    EXPECT_NEAR(out.temperatureC, 25.0f, 0.01f);
}

TEST(Aht20CodecTest, RejectsOneBitCorruption) {
    auto frame = makeAht20Frame(0x18u, 0x80000u, 0x60000u);
    frame[4] ^= 0x04u;
    aht20::Aht20Reading out{};
    EXPECT_FALSE(aht20::decodeAht20Frame(frame.data(), out));
}

TEST(Aht20CodecTest, RejectsBusyUncalibratedAndAllOnesFrames) {
    const auto busy = makeAht20Frame(0x88u, 0x80000u, 0x60000u);
    aht20::Aht20Reading out{};
    EXPECT_FALSE(aht20::decodeAht20Frame(busy.data(), out));

    const auto uncalibrated = makeAht20Frame(0x10u, 0x80000u, 0x60000u);
    EXPECT_FALSE(aht20::decodeAht20Frame(uncalibrated.data(), out));

    const std::array<uint8_t, 7> allOnes = {0xFFu, 0xFFu, 0xFFu, 0xFFu, 0xFFu, 0xFFu, 0xFFu};
    EXPECT_FALSE(aht20::decodeAht20Frame(allOnes.data(), out));
}

TEST(Aht20CodecTest, RejectsOutOfSpecTemperature) {
    // rawT = 0 -> -50.0 C (< -40 C), rawT = 0xFFFFF -> ~150.0 C (> 85 C).
    const auto tooCold = makeAht20Frame(0x18u, 0x80000u, 0x00000u);
    const auto tooHot = makeAht20Frame(0x18u, 0x80000u, 0xFFFFFu);
    aht20::Aht20Reading out{};
    EXPECT_FALSE(aht20::decodeAht20Frame(tooCold.data(), out));
    EXPECT_FALSE(aht20::decodeAht20Frame(tooHot.data(), out));
}

namespace {

constexpr aht20::TemperatureJumpGuardConfig kTestJumpConfig = {
    .minValidTempC = -20.0f,
    .maxValidTempC = 50.0f,
    .maxJumpC = 5.0f,
    .maxRateCPerMin = 1.5f,
    .maxWindowMs = 1800000uL,
    .stepConfirmToleranceC = 2.0f,
};

} // namespace

TEST(Aht20JumpGuardTest, AcceptsNormalDriftAndFlagsLargeJumpForReset) {
    aht20::TemperatureJumpGuard guard(kTestJumpConfig);

    EXPECT_FALSE(guard.needsResetAndRetry(4.9f, 0u));
    EXPECT_TRUE(guard.accept(4.9f, 0u));

    // Normal 3-minute drift is accepted without soft reset.
    EXPECT_FALSE(guard.needsResetAndRetry(5.4f, 180000u));
    EXPECT_TRUE(guard.accept(5.4f, 180000u));

    // 62.5 C spike triggers reset/retry and is rejected if it persists.
    EXPECT_TRUE(guard.needsResetAndRetry(62.5f, 360000u));
    EXPECT_FALSE(guard.accept(62.5f, 360000u));

    // Out-of-bounds cold spike also triggers reset/retry and is rejected.
    EXPECT_TRUE(guard.needsResetAndRetry(-25.0f, 360000u));
    EXPECT_FALSE(guard.accept(-25.0f, 360000u));

    // Normal reading after rejected spike is still accepted against last valid baseline.
    EXPECT_FALSE(guard.needsResetAndRetry(5.0f, 540000u));
    EXPECT_TRUE(guard.accept(5.0f, 540000u));
}

TEST(Aht20JumpGuardTest, RejectsSingleInBoundsGlitchAndConfirmsRealStepChange) {
    aht20::TemperatureJumpGuard guard(kTestJumpConfig);
    ASSERT_TRUE(guard.accept(5.0f, 0u));

    // Single in-bounds jump (e.g. 5 C -> 22 C) triggers reset and is rejected once.
    EXPECT_TRUE(guard.needsResetAndRetry(22.0f, 180000u));
    EXPECT_FALSE(guard.accept(22.0f, 180000u));

    // Repeating the same timestamp must not self-confirm the spike.
    EXPECT_FALSE(guard.accept(22.0f, 180000u));

    // Second consecutive interval confirming the new level updates the baseline.
    EXPECT_TRUE(guard.needsResetAndRetry(22.4f, 360000u));
    EXPECT_TRUE(guard.accept(22.4f, 360000u));

    // Subsequent readings near the new baseline pass normally.
    EXPECT_FALSE(guard.needsResetAndRetry(22.8f, 540000u));
    EXPECT_TRUE(guard.accept(22.8f, 540000u));
}

TEST(Aht20JumpGuardTest, HandlesLongOutageAndMillisWraparound) {
    aht20::TemperatureJumpGuard guard(kTestJumpConfig);

    // Seed baseline near 32-bit millis() wraparound.
    const uint32_t nearWrap = 0xFFFF0000u;
    ASSERT_TRUE(guard.accept(10.0f, nearWrap));

    // 3 minutes later after wraparound across 0: jump guard still active.
    const uint32_t afterWrap = nearWrap + 180000u;
    EXPECT_TRUE(guard.needsResetAndRetry(25.0f, afterWrap));
    EXPECT_FALSE(guard.accept(25.0f, afterWrap));

    // Zero-delta, future-baseline, and high-bit (0x7FFFFFFF / 0x80000000) boundaries.
    EXPECT_TRUE(guard.needsResetAndRetry(25.0f, nearWrap));
    EXPECT_FALSE(guard.needsResetAndRetry(25.0f, nearWrap - 100u));
    EXPECT_FALSE(guard.needsResetAndRetry(25.0f, nearWrap + 0x7FFFFFFFu));
    EXPECT_FALSE(guard.needsResetAndRetry(25.0f, nearWrap + 0x80000000u));

    // After > 30 min outage, an in-bounds reading is accepted without requiring confirmation.
    const uint32_t afterLongGap = nearWrap + 1800001u;
    EXPECT_FALSE(guard.needsResetAndRetry(25.0f, afterLongGap));
    EXPECT_TRUE(guard.accept(25.0f, afterLongGap));
}
