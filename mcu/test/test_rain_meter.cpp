#include <gtest/gtest.h>

#include <cmath>
#include <cstdint>

#include "RainMeterLogic.h"

namespace {

constexpr uint8_t kMagnetOk = 0x20;

} // namespace

TEST(Sensors, RainMeterAutoCalibrationTipAndWindShakeRejection) {
    sensors::RainMeterLogic meter(2.0f);
    meter.reset(0);

    uint32_t nowMs = 30;
    const auto feed = [&](uint16_t raw, bool diag) {
        sensors::RainMeterSample s;
        s.nowMs = nowMs;
        s.rawAngle = raw;
        s.i2cOk = true;
        s.hasDiag = diag;
        s.diagStatus = kMagnetOk;
        s.diagAgc = 85;
        s.samplePeriodMs = 30;
        nowMs += 30;
        return meter.step(s);
    };

    // Establish first resting cluster around raw=100 (rel=0).
    for (int i = 0; i < 10; ++i) {
        const auto res = feed(100, i == 0);
        EXPECT_FALSE(res.saveCalibration);
    }
    EXPECT_EQ(meter.state(), sensors::RainMeterState::CALIBRATING);

    // Move smoothly to second resting cluster at raw=300 (rel=200) and settle.
    feed(250, false);
    sensors::RainMeterStepResult calRes;
    for (int i = 0; i < 10; ++i) {
        calRes = feed(300, false);
        if (calRes.saveCalibration) {
            break;
        }
    }
    ASSERT_TRUE(calRes.saveCalibration);
    EXPECT_EQ(calRes.calibration.rawReference, 100u);
    EXPECT_EQ(calRes.calibration.restLeft, 0);
    EXPECT_EQ(calRes.calibration.restRight, 200);
    EXPECT_TRUE(meter.isCalibrated());
    EXPECT_EQ(meter.state(), sensors::RainMeterState::REST_RIGHT);

    // Full tip from right basin to left basin records one tip.
    bool sawTipSave = false;
    for (int i = 0; i < 8; ++i) {
        const auto res = feed(100, false);
        sawTipSave = sawTipSave || res.saveRtcBins;
    }
    EXPECT_TRUE(sawTipSave);
    EXPECT_EQ(meter.state(), sensors::RainMeterState::REST_LEFT);
    EXPECT_NEAR(meter.rainfall1h(), 2.0f, 0.1f);
    EXPECT_NEAR(meter.rainRate(), 2.0f, 0.01f);

    const RainData packed = meter.rainData();
    EXPECT_EQ(packed.rainfall_1h, weather::encodeRainAccumulation(meter.rainfall1h()));
    EXPECT_EQ(packed.rainRate, 20u);

    // Wind shake: cross crest+hysteresis (140) into TRANSIT_TO_RIGHT, then fall back below 60.
    for (int i = 0; i < 10; ++i) {
        feed(247, false);
        if (meter.state() == sensors::RainMeterState::TRANSIT_TO_RIGHT) {
            break;
        }
    }
    ASSERT_EQ(meter.state(), sensors::RainMeterState::TRANSIT_TO_RIGHT);

    const float rainBeforeShake = meter.rainfall1h();
    for (int i = 0; i < 8; ++i) {
        feed(100, false);
        if (meter.state() == sensors::RainMeterState::REST_LEFT) {
            break;
        }
    }
    EXPECT_EQ(meter.state(), sensors::RainMeterState::REST_LEFT);
    EXPECT_FLOAT_EQ(meter.rainfall1h(), rainBeforeShake);
}

TEST(Sensors, RainMeterJamDetectionRecoveryAndOutlier) {
    sensors::RainMeterLogic meter(2.0f);
    const sensors::RainCalibration cal = {.rawReference = 1000, .restLeft = 0, .restRight = 400};
    meter.applyCalibration(cal);
    meter.reset(0);

    uint32_t nowMs = 30;
    const auto feed = [&](uint16_t raw, bool diag) {
        sensors::RainMeterSample s;
        s.nowMs = nowMs;
        s.rawAngle = raw;
        s.i2cOk = true;
        s.hasDiag = diag;
        s.diagStatus = kMagnetOk;
        s.diagAgc = 85;
        s.samplePeriodMs = 30;
        nowMs += 30;
        return meter.step(s);
    };

    // First valid reading establishes prevPos=0 (at rawReference=1000).
    feed(1000, true);

    // Mechanical outlier > 350 counts increments glitchCount without moving state.
    feed(1450, false);
    EXPECT_EQ(meter.glitchCount(), 1u);
    EXPECT_EQ(meter.state(), sensors::RainMeterState::REST_LEFT);

    // Move in <350-count steps past crest+hysteresis (280) without reaching right stop (300).
    feed(1150, false);
    for (int i = 0; i < 8; ++i) {
        feed(1290, false);
        if (meter.state() == sensors::RainMeterState::TRANSIT_TO_RIGHT) {
            break;
        }
    }
    ASSERT_EQ(meter.state(), sensors::RainMeterState::TRANSIT_TO_RIGHT);

    // Stay mid-air past the 2000 ms jam timeout.
    nowMs += 2100;
    feed(1290, false);
    EXPECT_EQ(meter.state(), sensors::RainMeterState::JAMMED);
    EXPECT_TRUE(meter.isJammed());

    // Settle into right resting basin to clear the jam.
    for (int i = 0; i < 10; ++i) {
        feed(1400, false);
        if (!meter.isJammed()) {
            break;
        }
    }
    EXPECT_FALSE(meter.isJammed());
    EXPECT_EQ(meter.state(), sensors::RainMeterState::REST_RIGHT);
}

TEST(Sensors, RainMeterRollingWindowsAndDryDecay) {
    sensors::RainMeterLogic meter(2.0f);
    const sensors::RainCalibration cal = {.rawReference = 0, .restLeft = 0, .restRight = 400};
    meter.applyCalibration(cal);
    meter.reset(0);

    const auto feedAt = [&](uint32_t tMs, uint16_t raw, bool diag) {
        sensors::RainMeterSample s;
        s.nowMs = tMs;
        s.rawAngle = raw;
        s.i2cOk = true;
        s.hasDiag = diag;
        s.diagStatus = kMagnetOk;
        s.diagAgc = 85;
        s.samplePeriodMs = 30;
        return meter.step(s);
    };

    // First tip from REST_LEFT to REST_RIGHT.
    feedAt(30, 0, true);
    feedAt(60, 200, false);
    uint32_t tMs = 90;
    for (int i = 0; i < 8; ++i) {
        feedAt(tMs, 400, false);
        tMs += 30;
    }
    ASSERT_EQ(meter.state(), sensors::RainMeterState::REST_RIGHT);
    const float initialRate = meter.rainRate();
    const float initialRain = meter.rainfall1h();
    ASSERT_GT(initialRate, 0.0f);
    ASSERT_GT(initialRain, 0.0f);

    // Advancing 12 minutes dry (>10 min threshold) triggers minute rotation and rate decay.
    const auto decayRes = feedAt(720000uL, 400, false);
    EXPECT_TRUE(decayRes.saveRtcBins);
    EXPECT_LT(meter.rainRate(), initialRate);

    // Advancing past 60 minutes flushes the 1h bins while retaining the 24h accumulation.
    const auto hourRes = feedAt(3660000uL, 400, false);
    EXPECT_TRUE(hourRes.saveRtcBins);
    EXPECT_FLOAT_EQ(meter.rainfall1h(), 0.0f);
    EXPECT_NEAR(meter.rainfall24h(), initialRain, 0.01f);

    // Advancing 24 one-hour steps clears the 24h bins as well.
    for (uint32_t h = 2; h <= 25; ++h) {
        feedAt((h * 3600000uL) + 60000uL, 400, false);
    }
    EXPECT_FLOAT_EQ(meter.rainfall24h(), 0.0f);
}

TEST(Sensors, RainMeterFastTipNvsBootRestRightAndClamp) {
    // Boot from NVS while resting at REST_RIGHT seeds REST_RIGHT with zero phantom tips.
    sensors::RainMeterLogic nvsMeter(0.2f);
    nvsMeter.applyCalibration({.rawReference = 100, .restLeft = 0, .restRight = 400});
    nvsMeter.reset(0);

    sensors::RainMeterSample bootSample;
    bootSample.nowMs = 100;
    bootSample.rawAngle = 500; // +400 relative to rawReference=100 (REST_RIGHT)
    bootSample.i2cOk = true;
    bootSample.hasDiag = true;
    bootSample.diagStatus = kMagnetOk;
    bootSample.diagAgc = 90;
    bootSample.samplePeriodMs = 100;
    const auto bootRes = nvsMeter.step(bootSample);
    EXPECT_EQ(nvsMeter.state(), sensors::RainMeterState::REST_RIGHT);
    EXPECT_EQ(nvsMeter.glitchCount(), 0u);
    EXPECT_FALSE(bootRes.saveRtcBins);
    EXPECT_FLOAT_EQ(nvsMeter.rainfall1h(), 0.0f);

    // Fast tip > 350 counts (400-count span in 100 ms) confirms on 2nd sample without deadlock,
    // and rejected 1st sample still rotates rolling windows.
    sensors::RainMeterSample spike1;
    spike1.nowMs = 61000;
    spike1.rawAngle = 100; // -400 jump back to REST_LEFT
    spike1.i2cOk = true;
    spike1.samplePeriodMs = 100;
    const auto res1 = nvsMeter.step(spike1);
    EXPECT_EQ(nvsMeter.glitchCount(), 1u);
    EXPECT_TRUE(res1.saveRtcBins);
    EXPECT_EQ(nvsMeter.state(), sensors::RainMeterState::REST_RIGHT);

    sensors::RainMeterSample spike2 = spike1;
    spike2.nowMs = 61100;
    nvsMeter.step(spike2);
    EXPECT_EQ(nvsMeter.state(), sensors::RainMeterState::TRANSIT_TO_LEFT);

    sensors::RainMeterSample settle = spike1;
    settle.nowMs = 61200;
    const auto tipRes = nvsMeter.step(settle);
    EXPECT_TRUE(tipRes.saveRtcBins);
    EXPECT_EQ(nvsMeter.state(), sensors::RainMeterState::REST_LEFT);
    EXPECT_GT(nvsMeter.rainfall1h(), 0.0f);

    // rainData() clamps >= 655.35 mm to kInvalidUint16 - 1.
    sensors::RainMeterLogic clampMeter(700.0f);
    clampMeter.applyCalibration({.rawReference = 0, .restLeft = 0, .restRight = 200});
    clampMeter.reset(0);
    const auto feedClamp = [&](uint32_t tMs, uint16_t raw, bool diag) {
        sensors::RainMeterSample s;
        s.nowMs = tMs;
        s.rawAngle = raw;
        s.i2cOk = true;
        s.hasDiag = diag;
        s.diagStatus = kMagnetOk;
        s.diagAgc = 80;
        s.samplePeriodMs = 30;
        clampMeter.step(s);
    };
    feedClamp(30, 0, true);
    feedClamp(60, 120, false);
    for (int i = 0; i < 8; ++i) {
        feedClamp(90 + (static_cast<uint32_t>(i) * 30u), 200, false);
    }
    ASSERT_GT(clampMeter.rainfall1h(), 655.35f);
    const RainData packed = clampMeter.rainData();
    EXPECT_EQ(packed.rainfall_1h, weather::kInvalidUint16 - 1u);
    EXPECT_EQ(packed.rainfall_24h, weather::kInvalidUint16 - 1u);
    EXPECT_LE(packed.rainRate, weather::kInvalidUint16 - 1u);

    const sensors::RainMeterSnapshot snap = clampMeter.getSnapshotAndReset();
    EXPECT_TRUE(snap.ready);
    EXPECT_TRUE(snap.calibrated);
    EXPECT_FALSE(snap.jammed);
    EXPECT_EQ(snap.rainData.rainfall_1h, weather::kInvalidUint16 - 1u);
    EXPECT_EQ(clampMeter.glitchCount(), 0u);
}

TEST(Sensors, RainMeter640MsRestingPollTipAndPowerModePolicy) {
    sensors::RainMeterLogic meter(1.894075f);
    meter.applyCalibration({.rawReference = 100, .restLeft = 0, .restRight = 400});
    meter.reset(0);

    uint32_t nowMs = 30;
    const auto feed = [&](uint16_t raw, uint32_t periodMs, bool diag) {
        sensors::RainMeterSample s;
        s.nowMs = nowMs;
        s.rawAngle = raw;
        s.i2cOk = true;
        s.hasDiag = diag;
        s.diagStatus = kMagnetOk;
        s.diagAgc = 85;
        s.samplePeriodMs = periodMs;
        nowMs += periodMs;
        return meter.step(s);
    };

    // Settle into REST_LEFT at 30 ms active cadence -> enters resting LPM3 / 640 ms policy.
    for (int i = 0; i < 5; ++i) {
        feed(100, 30u, i == 0);
    }
    ASSERT_EQ(meter.state(), sensors::RainMeterState::REST_LEFT);
    ASSERT_TRUE(meter.isResting());
    EXPECT_EQ(meter.desiredAs5600Conf(), sensors::RainMeterLogic::kAs5600ConfRest);
    EXPECT_EQ(meter.desiredPollPeriodMs(30u, 640u), 640u);

    // Dry 640 ms polls remain resting in LPM3.
    for (int i = 0; i < 5; ++i) {
        const auto dryRes = feed(100, 640u, false);
        EXPECT_FALSE(dryRes.saveRtcBins);
    }
    ASSERT_TRUE(meter.isResting());

    // Bucket tips across stops (400 counts) during a 640 ms poll: exits resting immediately
    // into 30 ms active LPM2 polling, confirms on the next sample, records the tip, and
    // returns to resting LPM3 / 640 ms once settled at REST_RIGHT.
    feed(500, 640u, false);
    EXPECT_FALSE(meter.isResting());
    EXPECT_EQ(meter.desiredAs5600Conf(), sensors::RainMeterLogic::kAs5600ConfActive);
    EXPECT_EQ(meter.desiredPollPeriodMs(30u, 640u), 30u);

    bool tipRecorded = false;
    for (int i = 0; i < 10; ++i) {
        const auto res = feed(500, 30u, false);
        tipRecorded = tipRecorded || res.saveRtcBins;
        if (meter.isResting()) {
            break;
        }
    }
    EXPECT_TRUE(tipRecorded);
    EXPECT_EQ(meter.state(), sensors::RainMeterState::REST_RIGHT);
    EXPECT_TRUE(meter.isResting());
    EXPECT_EQ(meter.desiredAs5600Conf(), sensors::RainMeterLogic::kAs5600ConfRest);
    EXPECT_EQ(meter.desiredPollPeriodMs(30u, 640u), 640u);
    EXPECT_NEAR(meter.rainfall1h(), 1.894075f, 0.05f);
}

TEST(Sensors, RainMeterSlowAndPartialTipExitsFrom640MsResting) {
    sensors::RainMeterLogic meter(1.894075f);
    meter.applyCalibration({.rawReference = 100, .restLeft = 0, .restRight = 400});
    meter.reset(0);

    uint32_t nowMs = 30;
    const auto feed = [&](uint16_t raw, uint32_t periodMs, bool diag) {
        sensors::RainMeterSample s;
        s.nowMs = nowMs;
        s.rawAngle = raw;
        s.i2cOk = true;
        s.hasDiag = diag;
        s.diagStatus = kMagnetOk;
        s.diagAgc = 85;
        s.samplePeriodMs = periodMs;
        nowMs += periodMs;
        return meter.step(s);
    };

    // Settle into REST_LEFT -> LPM3 / 640 ms resting cadence.
    for (int i = 0; i < 5; ++i) {
        feed(100, 30u, i == 0);
    }
    ASSERT_TRUE(meter.isResting());

    // Partial wind-shake movement (abs(stepDelta) <= 350, e.g. 20 counts) at 640 ms cadence
    // immediately exits resting to 30 ms active LPM2 without incrementing glitchCount, then
    // settles back into REST_LEFT / 640 ms with zero phantom tips.
    feed(120, 640u, false);
    EXPECT_FALSE(meter.isResting());
    EXPECT_EQ(meter.glitchCount(), 0u);
    EXPECT_EQ(meter.desiredAs5600Conf(), sensors::RainMeterLogic::kAs5600ConfActive);
    EXPECT_EQ(meter.desiredPollPeriodMs(30u, 640u), 30u);

    for (int i = 0; i < 5; ++i) {
        feed(100, 30u, false);
    }
    ASSERT_TRUE(meter.isResting());
    EXPECT_EQ(meter.state(), sensors::RainMeterState::REST_LEFT);
    EXPECT_FLOAT_EQ(meter.rainfall1h(), 0.0f);

    // Slow tip (abs(stepDelta) <= 350, e.g. 150 counts) from 640 ms resting exits resting on the
    // first sample with zero glitch rejections, completes the tip at 30 ms active cadence, and
    // returns to resting LPM3 / 640 ms at REST_RIGHT.
    feed(250, 640u, false);
    EXPECT_FALSE(meter.isResting());
    EXPECT_EQ(meter.glitchCount(), 0u);
    EXPECT_EQ(meter.desiredAs5600Conf(), sensors::RainMeterLogic::kAs5600ConfActive);
    EXPECT_EQ(meter.desiredPollPeriodMs(30u, 640u), 30u);

    feed(350, 30u, false);
    feed(450, 30u, false);
    bool tipRecorded = false;
    for (int i = 0; i < 8; ++i) {
        const auto res = feed(500, 30u, false);
        tipRecorded = tipRecorded || res.saveRtcBins;
        if (meter.isResting()) {
            break;
        }
    }
    EXPECT_TRUE(tipRecorded);
    EXPECT_EQ(meter.glitchCount(), 0u);
    EXPECT_EQ(meter.state(), sensors::RainMeterState::REST_RIGHT);
    EXPECT_TRUE(meter.isResting());
    EXPECT_EQ(meter.desiredAs5600Conf(), sensors::RainMeterLogic::kAs5600ConfRest);
    EXPECT_EQ(meter.desiredPollPeriodMs(30u, 640u), 640u);
    EXPECT_NEAR(meter.rainfall1h(), 1.894075f, 0.05f);
}

TEST(Sensors, RainMeterWindFlutterSuppressionAndExtremeRateCeiling) {
    constexpr float kMmPerTip = 0.749738f;
    sensors::RainMeterLogic meter(kMmPerTip);
    ASSERT_TRUE(meter.applyCalibration({.rawReference = 100, .restLeft = 0, .restRight = 400}));
    meter.reset(0);
    EXPECT_GE(meter.minTipIntervalMs(), 4400u);

    uint32_t nowMs = 30;
    const auto feed = [&](uint16_t raw) {
        sensors::RainMeterSample s;
        s.nowMs = nowMs;
        s.rawAngle = raw;
        s.i2cOk = true;
        s.hasDiag = true;
        s.diagStatus = kMagnetOk;
        s.diagAgc = 26;
        s.samplePeriodMs = 30;
        nowMs += 30;
        return meter.step(s);
    };

    const auto moveTo = [&](uint16_t target) {
        for (int i = 0; i < 6; ++i) {
            feed(target);
        }
    };

    // Settle at REST_LEFT.
    moveTo(100);
    ASSERT_EQ(meter.state(), sensors::RainMeterState::REST_LEFT);

    // First transition establishes the baseline tip.
    moveTo(500);
    ASSERT_EQ(meter.state(), sensors::RainMeterState::REST_RIGHT);
    const float rainAfterFirstTip = meter.rainfall1h();
    ASSERT_NEAR(rainAfterFirstTip, kMmPerTip, 0.05f);

    // Sustained ~1 s/tip wind flutter (matching overnight incident): every rapid bounce must be
    // rejected continuously without leaking every Nth cycle, while state tracks physical stops.
    for (int cycle = 0; cycle < 5; ++cycle) {
        nowMs += 820u;
        moveTo(100);
        EXPECT_EQ(meter.state(), sensors::RainMeterState::REST_LEFT);

        nowMs += 820u;
        moveTo(500);
        EXPECT_EQ(meter.state(), sensors::RainMeterState::REST_RIGHT);
    }

    EXPECT_EQ(meter.rejectedTips(), 10u);
    EXPECT_FLOAT_EQ(meter.rainfall1h(), rainAfterFirstTip);
    EXPECT_LE(meter.rainRate(), sensors::RainMeterLogic::kMaxRainRateMmPerHour);

    // After flutter stops and >= minTipIntervalMs elapses, real extreme rain (~300 mm/h, 9 s/tip)
    // records cleanly while staying within the 600 mm/h ceiling.
    const float rainBeforeStorm = meter.rainfall1h();
    for (int i = 0; i < 4; ++i) {
        nowMs += 9000u;
        moveTo((i % 2 == 0) ? 100u : 500u);
    }
    EXPECT_EQ(meter.rejectedTips(), 10u);
    EXPECT_GT(meter.rainfall1h(), rainBeforeStorm + (3.5f * kMmPerTip));
    EXPECT_LE(meter.rainRate(), sensors::RainMeterLogic::kMaxRainRateMmPerHour);
    EXPECT_LE(meter.rainData().rainRate, 6000u);
}

TEST(Sensors, RainMeterRejectsDegenerateCalibrationSpan) {
    sensors::RainMeterLogic meter(0.75f);

    // Degenerate NVS calibration (< kMinCalibrationSpanCounts) is rejected.
    EXPECT_FALSE(meter.applyCalibration({.rawReference = 100, .restLeft = 0, .restRight = 50}));
    meter.reset(0);
    EXPECT_FALSE(meter.isCalibrated());
    EXPECT_EQ(meter.state(), sensors::RainMeterState::CALIBRATING);

    uint32_t nowMs = 30;
    const auto feed = [&](uint16_t raw, bool diag) {
        sensors::RainMeterSample s;
        s.nowMs = nowMs;
        s.rawAngle = raw;
        s.i2cOk = true;
        s.hasDiag = diag;
        s.diagStatus = kMagnetOk;
        s.diagAgc = 30;
        s.samplePeriodMs = 30;
        nowMs += 30;
        return meter.step(s);
    };

    // Establish first resting cluster at raw=100.
    for (int i = 0; i < 10; ++i) {
        feed(100, i == 0);
    }
    EXPECT_FALSE(meter.isCalibrated());

    // Moving by only 60 counts (< 120) must not lock calibration.
    for (int i = 0; i < 12; ++i) {
        const auto res = feed(160, false);
        EXPECT_FALSE(res.saveCalibration);
    }
    EXPECT_FALSE(meter.isCalibrated());
    EXPECT_EQ(meter.state(), sensors::RainMeterState::CALIBRATING);

    // Moving to a valid second stop (>= 120 counts away) completes calibration.
    sensors::RainMeterStepResult calRes;
    for (int i = 0; i < 12; ++i) {
        calRes = feed(340, false);
        if (calRes.saveCalibration) {
            break;
        }
    }
    ASSERT_TRUE(calRes.saveCalibration);
    EXPECT_TRUE(meter.isCalibrated());
    EXPECT_GE(calRes.calibration.restRight - calRes.calibration.restLeft,
              sensors::RainMeterLogic::kMinCalibrationSpanCounts);

    const sensors::RainMeterDebugInfo dbg = meter.debugInfo();
    EXPECT_TRUE(dbg.calibrated);
    EXPECT_GT(dbg.travelSpanDeg, 10.0f);
}

TEST(Sensors, RainMeterArrivalDwellRejectsSingleSampleGraze) {
    sensors::RainMeterLogic meter(0.75f);
    ASSERT_TRUE(meter.applyCalibration({.rawReference = 0, .restLeft = 0, .restRight = 400}));
    meter.reset(0);

    uint32_t nowMs = 30;
    const auto feed = [&](uint16_t raw, bool diag) {
        sensors::RainMeterSample s;
        s.nowMs = nowMs;
        s.rawAngle = raw;
        s.i2cOk = true;
        s.hasDiag = diag;
        s.diagStatus = kMagnetOk;
        s.diagAgc = 30;
        s.samplePeriodMs = 30;
        nowMs += 30;
        return meter.step(s);
    };

    // Start settled at REST_LEFT (0). center+hyst = 280, right stop band >= 300.
    feed(0, true);
    ASSERT_EQ(meter.state(), sensors::RainMeterState::REST_LEFT);

    // Enter TRANSIT_TO_RIGHT below the right stop band (filteredPos crosses 280, stays < 300).
    feed(290, false);
    feed(340, false);
    feed(340, false);
    feed(340, false);
    feed(340, false);
    ASSERT_EQ(meter.state(), sensors::RainMeterState::TRANSIT_TO_RIGHT);

    // Graze into the right stop band (>= 300) for exactly 1 sample, then bounce back below 280.
    feed(380, false);
    EXPECT_EQ(meter.state(), sensors::RainMeterState::TRANSIT_TO_RIGHT);
    EXPECT_FLOAT_EQ(meter.rainfall1h(), 0.0f);

    for (int i = 0; i < 8; ++i) {
        feed(0, false);
    }
    EXPECT_EQ(meter.state(), sensors::RainMeterState::REST_LEFT);
    EXPECT_FLOAT_EQ(meter.rainfall1h(), 0.0f);
    EXPECT_EQ(meter.rejectedTips(), 0u);
}

TEST(Sensors, RainMeterLightRainLongIntervalAndPostDecayRate) {
    constexpr float kMmPerTip = 1.894075f;
    sensors::RainMeterLogic meter(kMmPerTip);
    meter.applyCalibration({.rawReference = 0, .restLeft = 0, .restRight = 400});
    meter.reset(0);

    // Seed resting state at REST_LEFT so every triggerTipAt() starts from a known stop.
    sensors::RainMeterSample seed;
    seed.nowMs = 30u;
    seed.rawAngle = 0u;
    seed.i2cOk = true;
    seed.hasDiag = true;
    seed.diagStatus = kMagnetOk;
    seed.diagAgc = 85;
    seed.samplePeriodMs = 30;
    meter.step(seed);

    bool atRight = false;
    const auto triggerTipAt = [&](uint32_t tipTimeMs) {
        const uint16_t mid = 200;
        const uint16_t target = atRight ? 0 : 400;
        atRight = !atRight;
        for (int i = 0; i < 6; ++i) {
            sensors::RainMeterSample s;
            s.nowMs = tipTimeMs - 150u + (static_cast<uint32_t>(i) * 30u);
            s.rawAngle = (i == 0) ? mid : target;
            s.i2cOk = true;
            s.hasDiag = false;
            s.diagStatus = kMagnetOk;
            s.diagAgc = 85;
            s.samplePeriodMs = 30;
            meter.step(s);
        }
    };

    // First tip seeds mmPerTip_.
    uint32_t tMs = 1000u;
    triggerTipAt(tMs);
    EXPECT_NEAR(meter.rainRate(), kMmPerTip, 0.01f);

    // 2.0 mm/h (~56.8 min gap): rate decays to 0 before the next tip, which must seed rawRate
    // directly rather than blending 0.30 * rawRate + 0.70 * 0.
    tMs += 3409335u;
    triggerTipAt(tMs);
    EXPECT_NEAR(meter.rainRate(), 2.0f, 0.05f);

    // 1.0 mm/h (~113.6 min gap, > 3600 s old cutoff): still computes ~1.0 mm/h accurately.
    tMs += 6818670u;
    triggerTipAt(tMs);
    EXPECT_NEAR(meter.rainRate(), 1.0f, 0.05f);

    // Rapid tip within grace period (300 s, rawRate ~22.73 mm/h) still applies 0.30/0.70 EMA.
    const float prevRate = meter.rainRate();
    tMs += 300000u;
    triggerTipAt(tMs);
    const float expectedEma = (0.30f * ((3600.0f / 300.0f) * kMmPerTip)) + (0.70f * prevRate);
    EXPECT_NEAR(meter.rainRate(), expectedEma, 0.1f);

    // Dry gap exceeding 4 hours clears the interval baseline so a new storm seeds mmPerTip_.
    tMs += sensors::RainMeterLogic::kMaxRateIntervalMs + 60000u;
    triggerTipAt(tMs);
    EXPECT_NEAR(meter.rainRate(), kMmPerTip, 0.01f);
}
