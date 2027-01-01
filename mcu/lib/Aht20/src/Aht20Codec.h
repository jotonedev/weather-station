#ifndef AHT20_CODEC_H
#define AHT20_CODEC_H

#include <algorithm>
#include <cmath>
#include <cstddef>
#include <cstdint>

namespace aht20 {

inline uint8_t aht20Crc8(const uint8_t* data, size_t len) {
    if (data == nullptr) {
        return 0xFFu;
    }
    uint8_t crc = 0xFFu;
    for (size_t i = 0; i < len; ++i) {
        crc ^= data[i];
        for (int bit = 0; bit < 8; ++bit) {
            if ((crc & 0x80u) != 0u) {
                crc = static_cast<uint8_t>((crc << 1) ^ 0x31u);
            } else {
                crc = static_cast<uint8_t>(crc << 1);
            }
        }
    }
    return crc;
}

struct Aht20Reading {
    float temperatureC = 0.0f;
    float humidityPct = 0.0f;
};

inline bool decodeAht20Frame(const uint8_t frame[7], Aht20Reading& out) {
    // Bit 7 is BUSY (must be 0); bit 3 is CAL Enable (must be 1).
    if ((frame[0] & 0x80u) != 0u || (frame[0] & 0x08u) == 0u) {
        return false;
    }
    if (aht20Crc8(frame, 6) != frame[6]) {
        return false;
    }

    const uint32_t rawH = (static_cast<uint32_t>(frame[1]) << 12) |
                          (static_cast<uint32_t>(frame[2]) << 4) |
                          (static_cast<uint32_t>(frame[3]) >> 4);
    const uint32_t rawT = (static_cast<uint32_t>(frame[3] & 0x0Fu) << 16) |
                          (static_cast<uint32_t>(frame[4]) << 8) | static_cast<uint32_t>(frame[5]);

    const float humidity = static_cast<float>(rawH) * 100.0f / 1048576.0f;
    const float temperature = (static_cast<float>(rawT) * 200.0f / 1048576.0f) - 50.0f;

    if (temperature < -40.0f || temperature > 85.0f || humidity < 0.0f || humidity > 100.0f) {
        return false;
    }

    out.temperatureC = temperature;
    out.humidityPct = humidity;
    return true;
}

struct TemperatureJumpGuardConfig {
    float minValidTempC;
    float maxValidTempC;
    float maxJumpC;
    float maxRateCPerMin;
    uint32_t maxWindowMs;
    float stepConfirmToleranceC;
};

class TemperatureJumpGuard {
  public:
    explicit TemperatureJumpGuard(const TemperatureJumpGuardConfig& cfg) : _cfg(cfg) {}

    bool isWithinOperatingBounds(float tempC) const {
        return std::isfinite(tempC) && tempC >= _cfg.minValidTempC && tempC <= _cfg.maxValidTempC;
    }

    bool needsResetAndRetry(float tempC, uint32_t nowMs) const {
        if (!isWithinOperatingBounds(tempC)) {
            return true;
        }
        uint32_t elapsedMs = 0u;
        if (!_hasBaseline || !elapsedWithinWindow(nowMs, _lastValidMs, elapsedMs, false)) {
            return false;
        }
        return std::fabs(tempC - _lastValidTempC) > allowedDeltaC(elapsedMs);
    }

    bool accept(float tempC, uint32_t nowMs) {
        if (!isWithinOperatingBounds(tempC)) {
            _hasPendingStep = false;
            return false;
        }
        uint32_t elapsedMs = 0u;
        if (!_hasBaseline || !elapsedWithinWindow(nowMs, _lastValidMs, elapsedMs, false)) {
            _hasBaseline = true;
            _lastValidTempC = tempC;
            _lastValidMs = nowMs;
            _hasPendingStep = false;
            return true;
        }
        if (std::fabs(tempC - _lastValidTempC) <= allowedDeltaC(elapsedMs)) {
            _lastValidTempC = tempC;
            _lastValidMs = nowMs;
            _hasPendingStep = false;
            return true;
        }
        uint32_t pendingElapsedMs = 0u;
        if (_hasPendingStep && elapsedWithinWindow(nowMs, _pendingStepMs, pendingElapsedMs, true) &&
            std::fabs(tempC - _pendingStepTempC) <= _cfg.stepConfirmToleranceC) {
            _lastValidTempC = tempC;
            _lastValidMs = nowMs;
            _hasPendingStep = false;
            return true;
        }
        _hasPendingStep = true;
        _pendingStepTempC = tempC;
        _pendingStepMs = nowMs;
        return false;
    }

  private:
    bool elapsedWithinWindow(uint32_t nowMs, uint32_t prevMs, uint32_t& elapsedOut,
                             bool requirePositive) const {
        const int32_t signedDelta = static_cast<int32_t>(nowMs - prevMs);
        if (requirePositive ? (signedDelta <= 0) : (signedDelta < 0)) {
            return false;
        }
        const uint32_t elapsed = static_cast<uint32_t>(signedDelta);
        if (elapsed > _cfg.maxWindowMs) {
            return false;
        }
        elapsedOut = elapsed;
        return true;
    }

    float allowedDeltaC(uint32_t elapsedMs) const {
        const float elapsedMin = static_cast<float>(elapsedMs) / 60000.0f;
        return std::max(_cfg.maxJumpC, _cfg.maxRateCPerMin * elapsedMin);
    }

    TemperatureJumpGuardConfig _cfg;
    bool _hasBaseline = false;
    float _lastValidTempC = 0.0f;
    uint32_t _lastValidMs = 0u;
    bool _hasPendingStep = false;
    float _pendingStepTempC = 0.0f;
    uint32_t _pendingStepMs = 0u;
};

} // namespace aht20

#endif // AHT20_CODEC_H
