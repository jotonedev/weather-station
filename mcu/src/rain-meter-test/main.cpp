#include <Arduino.h>
#include <Wire.h>
#include <algorithm>
#include <cmath>
#include <cstdint>
#include <cstdlib>
#include <utility>

#include <AS5600.h>

#include "../control-node/constants.h"

#ifndef RAIN_TEST_SDA_PIN
#ifdef CONFIG_IDF_TARGET_ESP32S3
#define RAIN_TEST_SDA_PIN RAIN_METER_SDA_PIN
#else
#define RAIN_TEST_SDA_PIN 21
#endif
#endif

#ifndef RAIN_TEST_SCL_PIN
#ifdef CONFIG_IDF_TARGET_ESP32S3
#define RAIN_TEST_SCL_PIN RAIN_METER_SCL_PIN
#else
#define RAIN_TEST_SCL_PIN 22
#endif
#endif

namespace {

constexpr int kI2cSdaPin = RAIN_TEST_SDA_PIN;
constexpr int kI2cSclPin = RAIN_TEST_SCL_PIN;

constexpr uint8_t kStatusMagnetHigh = 0x08u;
constexpr uint8_t kStatusMagnetLow = 0x10u;
constexpr uint8_t kStatusMagnetDetect = 0x20u;

constexpr uint32_t kSamplePeriodMs = 30uL;
constexpr uint32_t kReportPeriodMs = 500uL;
constexpr uint16_t kSectorCount = 12;
constexpr int32_t kCountsPerRev = 4096;

// Tipping-bucket geometry thresholds mirroring lib/RainMeter RainMeterLogic.
constexpr int32_t kJumpRejectDelta = 350;
constexpr int32_t kJumpConfirmTolerance = 50;
constexpr int32_t kStillDelta = 2;
constexpr uint32_t kStillWindowMs = 250;
constexpr int32_t kClusterMinDist = 20;
constexpr int32_t kTransitJamTimeoutMs = 2000;

enum class BucketState : uint8_t {
    CALIBRATING = 0,
    REST_LEFT,
    TRANSIT_TO_RIGHT,
    REST_RIGHT,
    TRANSIT_TO_LEFT,
    JAMMED,
};

AS5600 as5600(&Wire);

struct RunningStat {
    uint16_t minVal = UINT16_MAX;
    uint16_t maxVal = 0;
    uint32_t count = 0;
    double mean = 0.0;
    double m2 = 0.0;

    void reset() {
        minVal = UINT16_MAX;
        maxVal = 0;
        count = 0;
        mean = 0.0;
        m2 = 0.0;
    }

    void update(uint16_t value) {
        if (value < minVal) {
            minVal = value;
        }
        if (value > maxVal) {
            maxVal = value;
        }
        count++;
        double d1 = static_cast<double>(value) - mean;
        mean += d1 / static_cast<double>(count);
        double d2 = static_cast<double>(value) - mean;
        m2 += d1 * d2;
    }

    uint16_t span() const {
        if (count == 0) {
            return 0;
        }
        return static_cast<uint16_t>(maxVal - minVal);
    }

    double stdDev() const {
        if (count < 2) {
            return 0.0;
        }
        return std::sqrt(m2 / static_cast<double>(count - 1));
    }
};

struct TippingState {
    bool hasReference = false;
    uint16_t rawReference = 0;
    int32_t currentPos = 0;
    int32_t prevPos = 0;
    int32_t pendingJumpPos = 0;
    uint8_t pendingJumpCount = 0;
    float filteredPos = 0.0f;
    uint32_t stillCount = 0;

    bool calibrated = false;
    int32_t restLeft = 0;
    int32_t restRight = 0;
    float centerPoint = 0.0f;
    float hysteresis = 6.0f;
    float travelSpan = 0.0f;
    bool hasClusterA = false;
    bool hasClusterB = false;
    int32_t clusterA = 0;
    int32_t clusterB = 0;

    BucketState state = BucketState::CALIBRATING;
    uint32_t transitStartMs = 0;
    bool jammed = false;

    uint32_t tipCount = 0;
    bool sawLeftRest = false;
    bool sawRightRest = false;

    uint16_t sectorMask = 0;

    void clearCalibration() {
        calibrated = false;
        hasClusterA = false;
        hasClusterB = false;
        state = BucketState::CALIBRATING;
        jammed = false;
    }

    void resetSession() {
        tipCount = 0;
        sawLeftRest = false;
        sawRightRest = false;
        sectorMask = 0;
    }

    void recomputeGeometry() {
        if (restLeft > restRight) {
            std::swap(restLeft, restRight);
        }
        travelSpan = static_cast<float>(restRight - restLeft);
        centerPoint = static_cast<float>(restLeft + restRight) / 2.0f;
        hysteresis = std::fmax(travelSpan * 0.20f, 6.0f);
    }
};

struct HealthStats {
    bool connected = false;
    int lastErr = AS5600_OK;
    uint16_t rawAngle = 0;
    uint16_t filtAngle = 0;
    uint8_t status = 0;
    uint8_t agc = 0;
    uint16_t magnitude = 0;
    bool md = false;
    bool ml = false;
    bool mh = false;

    RunningStat agcStat;
    RunningStat magStat;

    uint32_t i2cErrors = 0;
    uint32_t mdLostCount = 0;
    uint32_t mlHits = 0;
    uint32_t mhHits = 0;
    uint32_t jumpCount = 0;

    void resetStats() {
        agcStat.reset();
        magStat.reset();
        i2cErrors = 0;
        mdLostCount = 0;
        mlHits = 0;
        mhHits = 0;
        jumpCount = 0;
    }
};

HealthStats stats;
TippingState tip;
uint32_t lastSampleMs = 0;
uint32_t lastReportMs = 0;

int32_t shortestAngleDiff(uint16_t current, uint16_t reference) {
    int32_t diff = static_cast<int32_t>(current) - static_cast<int32_t>(reference);
    if (diff > 2048) {
        diff -= kCountsPerRev;
    } else if (diff < -2048) {
        diff += kCountsPerRev;
    }
    return diff;
}

const char* describeI2cAddress(uint8_t addr) {
    switch (addr) {
    case 0x36:
        return "AS5600 (rain meter)";
    case 0x38:
        return "AHT20";
    case 0x77:
        return "BMP180";
    default:
        return "unknown";
    }
}

void scanI2cBus() {
    Serial.printf("[I2C] Scanning Wire (SDA=GPIO%d, SCL=GPIO%d, %lu Hz)...\n", kI2cSdaPin,
                  kI2cSclPin, static_cast<unsigned long>(I2C_CLOCK_HZ));
    uint8_t foundCount = 0;
    bool foundAs5600 = false;

    for (uint8_t addr = 0x08u; addr <= 0x77u; addr++) {
        Wire.beginTransmission(addr);
        uint8_t err = Wire.endTransmission();
        if (err == 0) {
            foundCount++;
            if (addr == AS5600_DEFAULT_ADDRESS) {
                foundAs5600 = true;
            }
            Serial.printf("  - 0x%02X : %s\n", static_cast<unsigned int>(addr),
                          describeI2cAddress(addr));
        }
    }

    if (foundCount == 0) {
        Serial.println("[WARN] No I2C devices responded on Wire");
    }
    if (!foundAs5600) {
        Serial.printf(
            "[WARN] AS5600 (0x36) not found! Check SDA=GPIO%d, SCL=GPIO%d, 3.3V, GND, pull-ups\n",
            kI2cSdaPin, kI2cSclPin);
    }
}

bool configureSensor() {
    if (!as5600.begin(AS5600_SW_DIRECTION_PIN)) {
        stats.lastErr = as5600.lastError();
        return false;
    }

    as5600.setDirection(AS5600_CLOCK_WISE);
    as5600.setHysteresis(AS5600_HYST_LSB3);
    if (as5600.lastError() != AS5600_OK) {
        return false;
    }
    as5600.setSlowFilter(AS5600_SLOW_FILT_8X);
    if (as5600.lastError() != AS5600_OK) {
        return false;
    }
    as5600.setFastFilter(AS5600_FAST_FILT_NONE);
    if (as5600.lastError() != AS5600_OK) {
        return false;
    }
    as5600.setPowerMode(AS5600_POWERMODE_NOMINAL);
    if (as5600.lastError() != AS5600_OK) {
        return false;
    }
    as5600.setWatchDog(AS5600_WATCHDOG_OFF);
    return as5600.lastError() == AS5600_OK;
}

template <typename Fn, typename T> bool readChecked(Fn fn, T& out, int& errOut) {
    out = fn();
    errOut = as5600.lastError();
    return errOut == AS5600_OK;
}

void dumpRegisters() {
    uint16_t conf = 0;
    uint8_t pm = 0;
    uint8_t hyst = 0;
    uint8_t sf = 0;
    uint8_t ff = 0;
    uint8_t wd = 0;
    uint8_t zmco = 0;
    uint16_t zpos = 0;
    uint16_t mpos = 0;
    uint16_t mang = 0;
    int err = AS5600_OK;

    bool ok = readChecked([]() { return as5600.getConfiguration(); }, conf, err) &&
              readChecked([]() { return as5600.getPowerMode(); }, pm, err) &&
              readChecked([]() { return as5600.getHysteresis(); }, hyst, err) &&
              readChecked([]() { return as5600.getSlowFilter(); }, sf, err) &&
              readChecked([]() { return as5600.getFastFilter(); }, ff, err) &&
              readChecked([]() { return as5600.getWatchDog(); }, wd, err) &&
              readChecked([]() { return as5600.getZMCO(); }, zmco, err) &&
              readChecked([]() { return as5600.getZPosition(); }, zpos, err) &&
              readChecked([]() { return as5600.getMPosition(); }, mpos, err) &&
              readChecked([]() { return as5600.getMaxAngle(); }, mang, err);

    if (!ok) {
        Serial.printf("[WARN] Failed to dump AS5600 registers (err=%d)\n", err);
        return;
    }

    Serial.printf("[REG] CONF=0x%04X (PM=%u HYST=%u SF=%u FF=%u WD=%u) OTP(ZMCO=%u ZPOS=%u MPOS=%u "
                  "MANG=%u)\n",
                  static_cast<unsigned int>(conf), static_cast<unsigned int>(pm),
                  static_cast<unsigned int>(hyst), static_cast<unsigned int>(sf),
                  static_cast<unsigned int>(ff), static_cast<unsigned int>(wd),
                  static_cast<unsigned int>(zmco), static_cast<unsigned int>(zpos),
                  static_cast<unsigned int>(mpos), static_cast<unsigned int>(mang));

    if (zmco > 0 || zpos != 0 || mpos != 0 || mang != 0) {
        Serial.println(
            "[WARN] Non-default OTP or range registers detected; angular range may be clamped");
    }
}

uint16_t countCoveredSectors(uint16_t mask) {
    uint16_t covered = 0;
    for (uint16_t i = 0; i < kSectorCount; i++) {
        if ((mask & static_cast<uint16_t>(1u << i)) != 0) {
            covered++;
        }
    }
    return covered;
}

float computeMagRipplePct(const RunningStat& magStat) {
    if (magStat.count == 0 || magStat.mean <= 0.0) {
        return 0.0f;
    }
    return (static_cast<float>(magStat.span()) / static_cast<float>(magStat.mean)) * 100.0f;
}

const char* stateLabel(BucketState state) {
    switch (state) {
    case BucketState::CALIBRATING:
        return "CALIBRATING";
    case BucketState::REST_LEFT:
        return "REST_LEFT";
    case BucketState::TRANSIT_TO_RIGHT:
        return "TRANSIT_TO_RIGHT";
    case BucketState::REST_RIGHT:
        return "REST_RIGHT";
    case BucketState::TRANSIT_TO_LEFT:
        return "TRANSIT_TO_LEFT";
    case BucketState::JAMMED:
        return "JAMMED";
    }
    return "?";
}

const char* evaluateVerdict(float magRipplePct, uint16_t agcScale) {
    if (!stats.connected) {
        return "FAIL: Sensor not found on I2C";
    }
    if (!stats.md) {
        return "FAIL: No magnet detected (missing, too far, or axial)";
    }
    if (stats.ml) {
        return "WARN: Magnet too weak -> move magnet closer";
    }
    if (stats.mh) {
        return "WARN: Magnet too strong -> move magnet farther";
    }

    uint16_t agcLow = (agcScale <= 128u) ? 15u : 25u;
    uint16_t agcHigh = (agcScale <= 128u) ? 113u : 230u;
    if (stats.agc > agcHigh) {
        return "WARN: Magnet too far (AGC near max) -> move magnet closer";
    }
    if (stats.agc < agcLow) {
        return "WARN: Magnet too close (AGC near min) -> move magnet farther";
    }

    if (stats.agcStat.count >= 20u && (stats.agcStat.span() > 20u || magRipplePct > 25.0f)) {
        return "WARN: Wobble or off-center magnet (high AGC span or ripple)";
    }
    if (stats.i2cErrors > 0u || stats.mdLostCount > 0u || stats.mlHits > 0u || stats.mhHits > 0u ||
        stats.jumpCount > 0u) {
        return "WARN: Past faults recorded -> press 'r' and re-tip";
    }
    if (!tip.calibrated) {
        return "OK: Keep bucket still to learn both rest basins";
    }
    if (!tip.sawLeftRest || !tip.sawRightRest) {
        return "OK: Tip the bucket into the other basin";
    }
    if (tip.tipCount == 0u) {
        return "OK: Tip the bucket one full swing to count a tip";
    }
    return "OK: Assembly looks good!";
}

void trackSector(uint16_t raw) {
    uint16_t sector =
        static_cast<uint16_t>((static_cast<uint32_t>(raw) * kSectorCount) / kCountsPerRev);
    if (sector < kSectorCount) {
        tip.sectorMask |= static_cast<uint16_t>(1u << sector);
    }
}

void updateTippingState(uint16_t rawAngle, uint32_t nowMs) {
    const uint16_t angle = rawAngle & 0x0FFFu;
    if (!tip.hasReference) {
        tip.rawReference = angle;
        tip.hasReference = true;
        tip.currentPos = 0;
        tip.prevPos = 0;
        tip.filteredPos = 0.0f;
        return;
    }

    tip.currentPos = shortestAngleDiff(angle, tip.rawReference);

    // Kinematic outlier rejection: impossible mechanical jump (> 350 counts / sample).
    const int32_t stepDelta = tip.currentPos - tip.prevPos;
    if (std::abs(stepDelta) > kJumpRejectDelta) {
        if (tip.pendingJumpCount > 0 &&
            std::abs(tip.currentPos - tip.pendingJumpPos) <= kJumpConfirmTolerance) {
            tip.prevPos = tip.currentPos;
            tip.pendingJumpCount = 0;
            tip.stillCount = 0;
            if (std::abs(static_cast<float>(tip.currentPos) - tip.filteredPos) > 50.0f) {
                tip.filteredPos = static_cast<float>(tip.currentPos);
            }
        } else {
            stats.jumpCount++;
            tip.pendingJumpPos = tip.currentPos;
            tip.pendingJumpCount = 1;
            tip.stillCount = 0;
            return;
        }
    } else {
        tip.pendingJumpCount = 0;
        tip.prevPos = tip.currentPos;
    }

    tip.filteredPos = (0.35f * static_cast<float>(tip.currentPos)) + (0.65f * tip.filteredPos);

    if (std::abs(stepDelta) <= kStillDelta) {
        if (tip.stillCount < 1000) {
            tip.stillCount++;
        }
    } else {
        tip.stillCount = 0;
    }
    uint32_t stillThreshold = (kSamplePeriodMs > 0) ? (kStillWindowMs / kSamplePeriodMs) : 8u;
    if (stillThreshold < 4u) {
        stillThreshold = 4u;
    }
    const bool isStill = (tip.stillCount >= stillThreshold);

    if (!tip.calibrated) {
        tip.state = BucketState::CALIBRATING;
        if (isStill) {
            if (!tip.hasClusterA) {
                tip.clusterA = tip.currentPos;
                tip.hasClusterA = true;
            } else if (!tip.hasClusterB) {
                const int32_t dist = std::abs(tip.currentPos - tip.clusterA);
                if (dist >= kClusterMinDist) {
                    tip.clusterB = tip.currentPos;
                    tip.hasClusterB = true;
                    tip.restLeft = std::min(tip.clusterA, tip.clusterB);
                    tip.restRight = std::max(tip.clusterA, tip.clusterB);
                    tip.calibrated = true;
                    tip.recomputeGeometry();
                    Serial.printf("[INFO] Auto-calibrated: restLeft=%ld restRight=%ld counts "
                                  "(span %ld, ref=%u)\n",
                                  static_cast<long>(tip.restLeft), static_cast<long>(tip.restRight),
                                  static_cast<long>(tip.restRight - tip.restLeft),
                                  static_cast<unsigned int>(tip.rawReference));
                    tip.state = (std::abs(tip.currentPos - tip.restLeft) <
                                 std::abs(tip.currentPos - tip.restRight))
                                    ? BucketState::REST_LEFT
                                    : BucketState::REST_RIGHT;
                } else {
                    tip.clusterA =
                        static_cast<int32_t>((0.90f * static_cast<float>(tip.clusterA)) +
                                             (0.10f * static_cast<float>(tip.currentPos)));
                }
            }
        }
        return;
    }

    switch (tip.state) {
    case BucketState::REST_LEFT:
        if (isStill &&
            static_cast<float>(std::abs(tip.currentPos - tip.restLeft)) < tip.travelSpan * 0.30f) {
            tip.restLeft = static_cast<int32_t>((0.99f * static_cast<float>(tip.restLeft)) +
                                                (0.01f * static_cast<float>(tip.currentPos)));
            tip.recomputeGeometry();
        }
        if (tip.filteredPos > (tip.centerPoint + tip.hysteresis)) {
            tip.state = BucketState::TRANSIT_TO_RIGHT;
            tip.transitStartMs = nowMs;
        }
        break;

    case BucketState::TRANSIT_TO_RIGHT:
        if (tip.filteredPos >= (static_cast<float>(tip.restRight) - (tip.travelSpan * 0.25f))) {
            tip.tipCount++;
            tip.state = BucketState::REST_RIGHT;
            tip.sawRightRest = true;
            tip.jammed = false;
        } else if (tip.filteredPos < (tip.centerPoint - tip.hysteresis)) {
            tip.state = BucketState::REST_LEFT;
            tip.sawLeftRest = true;
        } else if (nowMs - tip.transitStartMs > static_cast<uint32_t>(kTransitJamTimeoutMs)) {
            tip.state = BucketState::JAMMED;
            tip.jammed = true;
        }
        break;

    case BucketState::REST_RIGHT:
        if (isStill &&
            static_cast<float>(std::abs(tip.currentPos - tip.restRight)) < tip.travelSpan * 0.30f) {
            tip.restRight = static_cast<int32_t>((0.99f * static_cast<float>(tip.restRight)) +
                                                 (0.01f * static_cast<float>(tip.currentPos)));
            tip.recomputeGeometry();
        }
        if (tip.filteredPos < (tip.centerPoint - tip.hysteresis)) {
            tip.state = BucketState::TRANSIT_TO_LEFT;
            tip.transitStartMs = nowMs;
        }
        break;

    case BucketState::TRANSIT_TO_LEFT:
        if (tip.filteredPos <= (static_cast<float>(tip.restLeft) + (tip.travelSpan * 0.25f))) {
            tip.tipCount++;
            tip.state = BucketState::REST_LEFT;
            tip.sawLeftRest = true;
            tip.jammed = false;
        } else if (tip.filteredPos > (tip.centerPoint + tip.hysteresis)) {
            tip.state = BucketState::REST_RIGHT;
            tip.sawRightRest = true;
        } else if (nowMs - tip.transitStartMs > static_cast<uint32_t>(kTransitJamTimeoutMs)) {
            tip.state = BucketState::JAMMED;
            tip.jammed = true;
        }
        break;

    case BucketState::JAMMED:
        if (isStill) {
            if (static_cast<float>(std::abs(tip.currentPos - tip.restLeft)) <
                tip.travelSpan * 0.30f) {
                tip.state = BucketState::REST_LEFT;
                tip.jammed = false;
            } else if (static_cast<float>(std::abs(tip.currentPos - tip.restRight)) <
                       tip.travelSpan * 0.30f) {
                tip.state = BucketState::REST_RIGHT;
                tip.jammed = false;
            }
        }
        break;

    case BucketState::CALIBRATING:
        tip.state = BucketState::CALIBRATING;
        break;
    }

    if (tip.state == BucketState::REST_LEFT) {
        tip.sawLeftRest = true;
    } else if (tip.state == BucketState::REST_RIGHT) {
        tip.sawRightRest = true;
    }
}

void sampleSensor() {
    if (!stats.connected) {
        if (!as5600.isConnected()) {
            stats.lastErr = AS5600_ERROR_I2C_READ_0;
            stats.i2cErrors++;
            return;
        }
        Serial.println("[INFO] AS5600 detected on I2C bus, configuring...");
        if (!configureSensor()) {
            stats.i2cErrors++;
            return;
        }
        dumpRegisters();
        stats.connected = true;
    }

    uint16_t raw = 0;
    uint16_t filt = 0;
    uint8_t status = 0;
    uint8_t agc = 0;
    uint16_t mag = 0;
    int err = AS5600_OK;

    bool ok = readChecked([]() { return as5600.rawAngle(); }, raw, err) &&
              readChecked([]() { return as5600.readAngle(); }, filt, err) &&
              readChecked([]() { return as5600.readStatus(); }, status, err) &&
              readChecked([]() { return as5600.readAGC(); }, agc, err) &&
              readChecked([]() { return as5600.readMagnitude(); }, mag, err);

    if (!ok) {
        stats.connected = false;
        stats.lastErr = err;
        stats.i2cErrors++;
        return;
    }

    stats.lastErr = AS5600_OK;
    stats.rawAngle = raw;
    stats.filtAngle = filt;
    stats.status = status;
    stats.agc = agc;
    stats.magnitude = mag;
    stats.md = (status & kStatusMagnetDetect) != 0u;
    stats.ml = (status & kStatusMagnetLow) != 0u;
    stats.mh = (status & kStatusMagnetHigh) != 0u;

    if (!stats.md) {
        stats.mdLostCount++;
        return;
    }

    stats.agcStat.update(agc);
    stats.magStat.update(mag);

    trackSector(raw);
    updateTippingState(raw, millis());
}

void printReport() {
    uint16_t coveredSectors = countCoveredSectors(tip.sectorMask);
    float magRipplePct = computeMagRipplePct(stats.magStat);
    uint16_t agcScale = (stats.agcStat.maxVal > 128u) ? 255u : 128u;
    const char* verdict = evaluateVerdict(magRipplePct, agcScale);

    if (!stats.connected) {
        Serial.printf("[%s] err=%d (check SDA=GPIO%d SCL=GPIO%d 3.3V) | I2C errors: %lu\n", verdict,
                      stats.lastErr, kI2cSdaPin, kI2cSclPin,
                      static_cast<unsigned long>(stats.i2cErrors));
        return;
    }

    const char* magnetState = "OK";
    if (!stats.md) {
        magnetState = "MISSING";
    } else if (stats.ml) {
        magnetState = "WEAK";
    } else if (stats.mh) {
        magnetState = "STRONG";
    }

    float angleDeg = static_cast<float>(stats.rawAngle) * AS5600_RAW_TO_DEGREES;
    uint32_t totalFaults =
        stats.i2cErrors + stats.mdLostCount + stats.mlHits + stats.mhHits + stats.jumpCount;
    float rainfallMm = static_cast<float>(tip.tipCount) * RAIN_METER_CALIBRATION_MM_PER_TIP;

    char covBar[kSectorCount + 1];
    for (uint16_t i = 0; i < kSectorCount; i++) {
        covBar[i] = ((tip.sectorMask & static_cast<uint16_t>(1u << i)) != 0) ? '#' : '.';
    }
    covBar[kSectorCount] = '\0';

    Serial.printf("[%s]\n", verdict);
    Serial.printf("  Bucket: %-15s | Pos: %5ld rel (%5.1f deg) | Angle: %5.1f deg | Sweep: %u/12 "
                  "[%s]\n",
                  stateLabel(tip.state), static_cast<long>(tip.currentPos), angleDeg, angleDeg,
                  static_cast<unsigned int>(coveredSectors), covBar);
    Serial.printf("  Tips: %lu | Rain: %.2f mm (%.6f mm/tip) | Jams: %s\n",
                  static_cast<unsigned long>(tip.tipCount), rainfallMm,
                  static_cast<double>(RAIN_METER_CALIBRATION_MM_PER_TIP),
                  tip.jammed ? "YES" : "no");
    Serial.printf("  Magnet: %s | AGC: %u/%u (target 32-96, span %u) | Ripple: %.1f%% | Faults: ",
                  magnetState, static_cast<unsigned int>(stats.agc),
                  static_cast<unsigned int>(agcScale),
                  static_cast<unsigned int>(stats.agcStat.span()), magRipplePct);
    if (totalFaults == 0u) {
        Serial.println("0");
    } else {
        Serial.printf(
            "%lu (i2c=%lu lost=%lu weak=%lu strong=%lu jumps=%lu)\n",
            static_cast<unsigned long>(totalFaults), static_cast<unsigned long>(stats.i2cErrors),
            static_cast<unsigned long>(stats.mdLostCount), static_cast<unsigned long>(stats.mlHits),
            static_cast<unsigned long>(stats.mhHits), static_cast<unsigned long>(stats.jumpCount));
    }
}

void handleSerialCommands() {
    while (Serial.available() > 0) {
        int ch = Serial.read();
        if (ch == 'r' || ch == 'R') {
            stats.resetStats();
            tip.resetSession();
            Serial.println("[INFO] Stats and tip count reset");
        } else if (ch == 'c' || ch == 'C') {
            tip.clearCalibration();
            Serial.println("[INFO] Calibration cleared; keep bucket still to re-learn basins");
        } else if (ch == 's' || ch == 'S') {
            scanI2cBus();
            if (as5600.isConnected()) {
                dumpRegisters();
            }
        }
    }
}

void printBanner() {
    Serial.println("\n====================================================");
    Serial.println("  Rain Meter AS5600 Tipping Bucket Test");
    Serial.println("====================================================");
    Serial.printf("Pins: SDA=GPIO%d, SCL=GPIO%d @ %lu Hz\n", kI2cSdaPin, kI2cSclPin,
                  static_cast<unsigned long>(I2C_CLOCK_HZ));
    Serial.println("Healthy targets (3.3V): MD=1 ML=0 MH=0 | AGC ~32..96 (ideal ~64)");
    Serial.println("Healthy tip check: both basins learned, 1 tip per full swing, 0 faults");
    Serial.printf("Rain volume per tip: %.6f mm (funnel r=55mm, bucket 18ml)\n",
                  static_cast<double>(RAIN_METER_CALIBRATION_MM_PER_TIP));
    Serial.println("Commands: 'r' = reset stats | 'c' = re-learn basins | 's' = rescan I2C");
    Serial.println("----------------------------------------------------");
}

} // namespace

void setup() {
    Serial.begin(115200);
    delay(500);
    printBanner();

    Wire.begin(kI2cSdaPin, kI2cSclPin, I2C_CLOCK_HZ);
    Wire.setTimeOut(I2C_TIMEOUT_MS);

    scanI2cBus();
    if (configureSensor()) {
        stats.connected = true;
        dumpRegisters();
    } else {
        stats.connected = false;
        Serial.println("[WARN] Initial AS5600 configuration failed; will retry on Wire");
    }

    lastSampleMs = millis();
    lastReportMs = lastSampleMs;
}

void loop() {
    handleSerialCommands();

    uint32_t nowMs = millis();
    if (nowMs - lastSampleMs >= kSamplePeriodMs) {
        lastSampleMs = nowMs;
        sampleSensor();
    }

    if (nowMs - lastReportMs >= kReportPeriodMs) {
        lastReportMs = nowMs;
        printReport();
    }

    delay(1);
}