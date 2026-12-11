#ifndef ANEMOMETER_STATE_H
#define ANEMOMETER_STATE_H

#include <As5600Conf.h>
#include <MagnetDiagnostics.h>
#include <cstddef>
#include <cstdint>

namespace sensors {

struct AnemometerSample {
    uint32_t nowMs = 0;
    uint32_t nowUs = 0;
    uint16_t rawAngle = 0;
    bool i2cOk = false;
    bool hasDiag = false;
    uint8_t diagStatus = 0;
    uint8_t diagAgc = 0;
    uint16_t diagMagnitude = 0;
};

struct AnemometerSnapshot {
    bool ready = false;
    float meanWindSpeed = 0.0f;
    float gustWindSpeed = 0.0f;
    uint8_t lastStatus = 0;
    uint8_t lastAgc = 0;
    uint16_t agcVariance = 0;
};

class AnemometerState {
  public:
    explicit AnemometerState(float speedFactor) : speedFactor_(speedFactor) {}

    void reset(uint32_t nowMs);
    void step(const AnemometerSample& sample);

    float rpm() const { return filteredRpm_; }
    float windSpeed() const;
    AnemometerSnapshot getSnapshotAndReset();

    static constexpr uint16_t kAs5600ConfActive = as5600::kConfLpm1;
    static constexpr uint16_t kAs5600ConfStandstill = as5600::kConfLpm3;

    bool ready() const { return diag_.sensorReady; }
    bool isStandstill() const { return isStandstill_; }
    uint16_t desiredAs5600Conf() const {
        return isStandstill_ ? kAs5600ConfStandstill : kAs5600ConfActive;
    }
    uint32_t desiredPollPeriodMs(uint32_t activeMs, uint32_t standstillMs) const {
        return isStandstill_ ? standstillMs : activeMs;
    }
    uint8_t lastStatus() const { return diag_.lastStatus; }
    uint16_t lastMagnitude() const { return diag_.lastMagnitude; }
    uint32_t glitchCount() const { return glitchCount_; }
    int64_t cumulativeCounts() const { return cumulativeCounts_; }
    uint32_t lastHeartbeatMs() const { return lastHeartbeatMs_; }

  private:
    float meanRpm() const;
    float meanWindSpeed() const;
    float gustWindSpeed() const;
    float windSpeedFromRpm(float rpm) const;
    void recordIntervalSample(float dtSec, bool updateGust);
    void resetInterval();

    static constexpr size_t kWindowSize = 15;
    static constexpr uint32_t kMaxStepDtUs = 200000u;
    struct Sample {
        int64_t counts;
        uint32_t timeUs;
    };

    MagnetDiagnostics diag_;
    uint32_t lastHeartbeatMs_ = 0;
    int32_t lastRawAngle_ = -1;
    // Timestamp (us) of the last non-glitch sample, used for outlier rejection and dropout timing.
    uint32_t prevValidSampleUs_ = 0;
    // Timestamp (us) of the previous step() call (valid or glitch), used for per-step dt.
    uint32_t prevStepUs_ = 0;
    // Explicit guard because prevStepUs_ == 0 is a valid timestamp at boot or on wraparound.
    bool hasPrevStep_ = false;
    int64_t cumulativeCounts_ = 0;
    uint32_t consecutiveGlitches_ = 0;
    bool inDropout_ = false;
    bool dropoutExpired_ = false;
    uint32_t dropoutStartMicros_ = 0;
    int8_t rotationDirection_ = 1;

    Sample history_[kWindowSize] = {};
    size_t historyIdx_ = 0;
    size_t historyCount_ = 0;

    float filteredRpm_ = 0.0f;
    float gustFilteredRpm_ = 0.0f;
    float peakGustRpm_ = 0.0f;
    double intervalRpmTimeSum_ = 0.0;
    double intervalDurationSec_ = 0.0;
    const float speedFactor_;
    uint32_t glitchCount_ = 0;

    static constexpr uint32_t kStandstillHoldMs = 3000u;
    bool standstillTracking_ = false;
    uint32_t standstillSinceMs_ = 0;
    bool isStandstill_ = false;
};

} // namespace sensors

#endif // ANEMOMETER_STATE_H
