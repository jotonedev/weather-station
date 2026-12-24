#ifndef RAIN_METER_LOGIC_H
#define RAIN_METER_LOGIC_H

#include <As5600Conf.h>
#include <MagnetDiagnostics.h>
#include <Weather.h>
#include <cstddef>
#include <cstdint>

namespace sensors {

enum class RainMeterState : uint8_t {
    UNINITIALIZED = 0,
    CALIBRATING,
    REST_LEFT,
    TRANSIT_TO_RIGHT,
    REST_RIGHT,
    TRANSIT_TO_LEFT,
    JAMMED
};

struct RainCalibration {
    uint16_t rawReference = 0;
    int32_t restLeft = 0;
    int32_t restRight = 0;
};

struct RainRollingBins {
    float minuteBins[60] = {};
    float hourBins[24] = {};
    uint16_t currentMinuteIdx = 0;
    uint16_t currentHourIdx = 0;
    float currentRainRate = 0.0f;
};

struct RainMeterSample {
    uint32_t nowMs = 0;
    uint16_t rawAngle = 0;
    bool i2cOk = false;
    bool hasDiag = false;
    uint8_t diagStatus = 0;
    uint8_t diagAgc = 0;
    uint16_t diagMagnitude = 0;
    uint32_t samplePeriodMs = 30;
};

struct RainMeterStepResult {
    bool saveCalibration = false;
    RainCalibration calibration = {};
    bool saveRtcBins = false;
};

struct RainMeterSnapshot {
    bool ready = false;
    bool calibrated = false;
    bool jammed = false;
    RainData rainData = {};
};

struct RainMeterDebugInfo {
    RainMeterState state = RainMeterState::UNINITIALIZED;
    bool calibrated = false;
    bool jammed = false;
    float angleDeg = 0.0f;
    float restLeftDeg = 0.0f;
    float restRightDeg = 0.0f;
    float travelSpanDeg = 0.0f;
    float rainfall1h = 0.0f;
    float rainRate = 0.0f;
    uint32_t glitchCount = 0;
    uint32_t rejectedTips = 0;
};

class RainMeterLogic {
  public:
    explicit RainMeterLogic(float mmPerTip) : mmPerTip_(mmPerTip) {}

    bool applyCalibration(const RainCalibration& cal);
    void reset(uint32_t nowMs);
    void loadRollingBins(const RainRollingBins& bins);
    void clearRollingBins();
    RainRollingBins exportRollingBins() const;

    RainMeterStepResult step(const RainMeterSample& sample);

    static constexpr uint16_t kAs5600ConfActive = as5600::kConfLpm2;
    static constexpr uint16_t kAs5600ConfRest = as5600::kConfLpm3;
    // Physical rain_rate ceiling (600 mm/h) blocks wind-induced bucket flutter while allowing
    // extreme cloudbursts and staying well within data-ingest's 3000 mm/h validation bound.
    static constexpr float kMaxRainRateMmPerHour = 600.0f;
    // Minimum travel span between resting stops (~10.5 deg) to reject degenerate calibration.
    static constexpr int32_t kMinCalibrationSpanCounts = 120;
    // Absolute lower floor between valid tips regardless of bucket volume.
    static constexpr uint32_t kMinTipIntervalMs = 1500uL;
    // Consecutive samples inside the destination stop band required to confirm a tip.
    static constexpr uint8_t kArrivalConfirmSamples = 2u;
    // Accept tip intervals up to 4 hours so light rain remains measurable on coarse buckets.
    static constexpr float kMaxRateIntervalSeconds = 14400.0f;
    static constexpr uint32_t kMaxRateIntervalMs = 14400000uL;
    static constexpr uint32_t kDryDecayGraceMs = 600000uL;
    static constexpr float kMinRainRateMmPerHour = 0.05f;

    bool isResting() const;
    uint16_t desiredAs5600Conf() const { return isResting() ? kAs5600ConfRest : kAs5600ConfActive; }
    uint32_t desiredPollPeriodMs(uint32_t activeMs, uint32_t restMs) const {
        return isResting() ? restMs : activeMs;
    }
    bool ready() const { return diag_.sensorReady; }
    float rainfall1h() const;
    float rainfall24h() const;
    float rainRate() const { return currentRainRate_; }
    RainData rainData() const;
    RainMeterSnapshot getSnapshotAndReset();
    RainMeterState state() const { return currentState_; }

    bool isCalibrated() const { return calibrated_; }
    bool isJammed() const { return jammed_; }
    float currentAngleDegrees() const { return static_cast<float>(currentPos_) * kRawToDegrees; }
    float tipTravelDegrees() const { return travelSpan_ * kRawToDegrees; }
    uint8_t lastStatus() const { return diag_.lastStatus; }
    uint8_t lastAgc() const { return diag_.lastAgc; }
    uint16_t lastMagnitude() const { return diag_.lastMagnitude; }
    uint16_t agcVariance() const { return diag_.agcVariance(); }
    uint32_t glitchCount() const { return glitchCount_; }
    uint32_t rejectedTips() const { return rejectedTips_; }
    uint32_t minTipIntervalMs() const;
    RainMeterDebugInfo debugInfo() const;
    uint32_t lastHeartbeatMs() const { return lastHeartbeatMs_; }

    void resetStats();
    void clearCalibration();
    void setMmPerTip(float mm) { mmPerTip_ = mm; }
    float mmPerTip() const { return mmPerTip_; }

    static int32_t shortestAngleDiff(uint16_t current, uint16_t reference);

  private:
    MagnetDiagnostics diag_;
    uint32_t lastHeartbeatMs_ = 0;
    float mmPerTip_ = 0.0f;

    bool hasReference_ = false;
    bool hasInitialSample_ = false;
    uint16_t rawReference_ = 0;
    int32_t currentPos_ = 0;
    int32_t prevPos_ = 0;
    int32_t pendingJumpPos_ = 0;
    uint8_t pendingJumpCount_ = 0;
    float filteredPos_ = 0.0f;
    uint32_t stillCount_ = 0;

    bool calibrated_ = false;
    int32_t restLeft_ = 0;
    int32_t restRight_ = 0;
    float centerPoint_ = 0.0f;
    float hysteresis_ = 6.0f;
    float travelSpan_ = 0.0f;
    bool hasClusterA_ = false;
    bool hasClusterB_ = false;
    int32_t clusterA_ = 0;
    int32_t clusterB_ = 0;

    RainMeterState currentState_ = RainMeterState::UNINITIALIZED;
    uint32_t transitStartMs_ = 0;
    uint8_t arrivalSamples_ = 0;
    bool jammed_ = false;

    bool hasLastTip_ = false;
    uint32_t lastTipMs_ = 0;
    bool hasLastTransition_ = false;
    uint32_t lastTransitionMs_ = 0;
    float currentRainRate_ = 0.0f;

    float minuteBins_[60] = {};
    size_t currentMinuteIdx_ = 0;
    uint32_t lastMinuteTickMs_ = 0;

    float hourBins_[24] = {};
    size_t currentHourIdx_ = 0;
    uint32_t lastHourTickMs_ = 0;

    uint32_t glitchCount_ = 0;
    uint32_t consecutiveGlitches_ = 0;
    uint32_t rejectedTips_ = 0;

    bool completeTransition(uint32_t nowMs, RainMeterState targetState);
    void recordTip(uint32_t nowMs);
    bool updateRollingWindows(uint32_t nowMs);
    void recomputeGeometry();
};

} // namespace sensors

#endif // RAIN_METER_LOGIC_H
