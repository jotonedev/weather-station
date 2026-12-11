#ifndef WIND_VANE_STATE_H
#define WIND_VANE_STATE_H

#include <MagnetDiagnostics.h>
#include <cstdint>

namespace sensors {

struct WindVaneSample {
    uint32_t nowMs = 0;
    uint16_t rawAngle = 0;
    bool i2cOk = false;
    bool hasDiag = false;
    uint8_t diagStatus = 0;
    uint8_t diagAgc = 0;
    uint16_t diagMagnitude = 0;
    uint32_t samplePeriodMs = 1000;
};

struct WindVaneSnapshot {
    bool ready = false;
    float angle = 0.0f;
    uint8_t lastStatus = 0;
    uint8_t lastAgc = 0;
    uint16_t agcVariance = 0;
};

class WindVaneState {
  public:
    explicit WindVaneState(float calibrationOffset) : calibrationOffset_(calibrationOffset) {}

    void reset(uint32_t nowMs);
    void step(const WindVaneSample& sample);

    void setCalibrationOffset(float offset);
    WindVaneSnapshot getSnapshotAndReset();

    static uint32_t desiredPollPeriodMs(bool anemometerStandstill, uint32_t activeMs,
                                        uint32_t standstillMs) {
        return anemometerStandstill ? standstillMs : activeMs;
    }

    bool ready() const { return diag_.sensorReady; }
    float angle() const { return currentAngle_; }
    float rawAngle() const { return rawAngleDegrees_; }
    uint32_t glitchCount() const { return glitchCount_; }
    uint32_t lastHeartbeatMs() const { return lastHeartbeatMs_; }

  private:
    MagnetDiagnostics diag_;
    float calibrationOffset_ = 0.0f;
    uint32_t lastHeartbeatMs_ = 0;
    float currentAngle_ = 0.0f;
    float rawAngleDegrees_ = 0.0f;
    float vecX_ = 1.0f;
    float vecY_ = 0.0f;
    bool hasFirstSample_ = false;
    uint32_t glitchCount_ = 0;
};

} // namespace sensors

#endif // WIND_VANE_STATE_H
