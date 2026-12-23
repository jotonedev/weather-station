#ifndef PMS_DUTY_CYCLE_H
#define PMS_DUTY_CYCLE_H

#include <cstddef>
#include <cstdint>

namespace pms7003 {

inline constexpr uint8_t kCmdSleep[7] = {0x42, 0x4D, 0xE4, 0x00, 0x00, 0x01, 0x73};
inline constexpr uint8_t kCmdWakeUp[7] = {0x42, 0x4D, 0xE4, 0x00, 0x01, 0x01, 0x74};
inline constexpr uint8_t kCmdActive[7] = {0x42, 0x4D, 0xE1, 0x00, 0x01, 0x01, 0x71};

struct PmsFrame {
    uint16_t pm1_0_sp = 0;
    uint16_t pm2_5_sp = 0;
    uint16_t pm10_0_sp = 0;
    uint16_t pm1_0_ae = 0;
    uint16_t pm2_5_ae = 0;
    uint16_t pm10_0_ae = 0;
    uint16_t rawGt0_3 = 0;
    uint16_t rawGt0_5 = 0;
    uint16_t rawGt1_0 = 0;
    uint16_t rawGt2_5 = 0;
    uint16_t rawGt5_0 = 0;
    uint16_t rawGt10_0 = 0;
    uint8_t version = 0;
};

class PmsStreamParser {
  public:
    void reset() {
        index_ = 0;
        expectedTotal_ = 0;
    }

    bool feed(uint8_t byte, PmsFrame& out) {
        if (index_ == 0u) {
            if (byte == 0x42u) {
                buf_[0] = byte;
                index_ = 1u;
            }
            return false;
        }

        if (index_ == 1u) {
            if (byte == 0x4Du) {
                buf_[1] = byte;
                index_ = 2u;
            } else if (byte == 0x42u) {
                buf_[0] = byte;
                index_ = 1u;
            } else {
                index_ = 0u;
            }
            return false;
        }

        buf_[index_++] = byte;

        if (index_ == 4u) {
            const uint16_t frameLen = readBeU16(&buf_[2]);
            if (frameLen == 28u) {
                expectedTotal_ = 32u;
            } else if (frameLen == 4u) {
                expectedTotal_ = 8u;
            } else {
                reset();
            }
            return false;
        }

        if (index_ < 4u || index_ < expectedTotal_) {
            return false;
        }

        const size_t total = expectedTotal_;
        reset();

        uint16_t sum = 0u;
        for (size_t i = 0; i < total - 2u; ++i) {
            sum = static_cast<uint16_t>(sum + buf_[i]);
        }
        const uint16_t expectedChecksum = readBeU16(&buf_[total - 2u]);
        if (sum != expectedChecksum) {
            ++checksumErrorCount_;
            return false;
        }

        if (total == 8u) {
            ++ackCount_;
            return false;
        }

        out.pm1_0_sp = readBeU16(&buf_[4]);
        out.pm2_5_sp = readBeU16(&buf_[6]);
        out.pm10_0_sp = readBeU16(&buf_[8]);
        out.pm1_0_ae = readBeU16(&buf_[10]);
        out.pm2_5_ae = readBeU16(&buf_[12]);
        out.pm10_0_ae = readBeU16(&buf_[14]);
        out.rawGt0_3 = readBeU16(&buf_[16]);
        out.rawGt0_5 = readBeU16(&buf_[18]);
        out.rawGt1_0 = readBeU16(&buf_[20]);
        out.rawGt2_5 = readBeU16(&buf_[22]);
        out.rawGt5_0 = readBeU16(&buf_[24]);
        out.rawGt10_0 = readBeU16(&buf_[26]);
        out.version = buf_[28];

        if (!isPhysicallyConsistent(out)) {
            ++sanityErrorCount_;
            return false;
        }
        return true;
    }

    uint32_t checksumErrorCount() const { return checksumErrorCount_; }
    uint32_t sanityErrorCount() const { return sanityErrorCount_; }
    uint32_t ackCount() const { return ackCount_; }

  private:
    static bool isPhysicallyConsistent(const PmsFrame& f) {
        const bool massOk = (f.pm1_0_ae <= f.pm2_5_ae) && (f.pm2_5_ae <= f.pm10_0_ae);
        const bool countsOk = (f.rawGt0_3 >= f.rawGt0_5) && (f.rawGt0_5 >= f.rawGt1_0) &&
                              (f.rawGt1_0 >= f.rawGt2_5) && (f.rawGt2_5 >= f.rawGt5_0) &&
                              (f.rawGt5_0 >= f.rawGt10_0);
        return massOk && countsOk;
    }

    static uint16_t readBeU16(const uint8_t* p) {
        return static_cast<uint16_t>((static_cast<uint16_t>(p[0]) << 8) | p[1]);
    }

    uint8_t buf_[32] = {};
    size_t index_ = 0;
    size_t expectedTotal_ = 0;
    uint32_t checksumErrorCount_ = 0;
    uint32_t sanityErrorCount_ = 0;
    uint32_t ackCount_ = 0;
};

enum class PmsState : uint8_t {
    Sleeping,
    WarmingUp,
    Reading,
};

struct PmsConfig {
    uint32_t sampleIntervalMs = 1800000u;
    uint32_t warmupMs = 30000u;
    uint32_t readTimeoutMs = 10000u;
    uint32_t reportExpiryMs = 1800000u;
    uint32_t sleepRetryMs = 5000u;
    uint32_t disconnectedRetryMs = 3600000u;
    float humidityStopPct = 92.0f;
    float humidityResumePct = 88.0f;
    uint8_t humidityResumeReadings = 5u;
    uint8_t sampleFrames = 5u;
};

struct PmsActions {
    bool sendWakeUp = false;
    bool sendSleep = false;
    bool flushRx = false;
    bool warnActiveInSleep = false;
    bool warnReadTimeout = false;
};

class PmsDutyCycle {
  public:
    static constexpr uint8_t kBackoffTimeoutThreshold = 2u;
    static constexpr uint8_t kMaxSampleFrames = 9u;

    explicit PmsDutyCycle(const PmsConfig& config = PmsConfig{}) : config_(config) {}

    void begin(uint32_t nowMs);
    void updateHumidity(float humidityPct, bool valid);
    bool humidityInhibited() const;
    PmsActions poll(uint32_t nowMs, const uint8_t* rxBytes, size_t rxLen);
    bool hasPendingReport(uint32_t nowMs);
    const PmsFrame& latestFrame() const;
    void markReportDelivered();
    PmsState state() const;
    uint32_t nextEventDelayMs(uint32_t nowMs) const;
    bool timedOut() const;
    const PmsStreamParser& parser() const;

  private:
    uint32_t currentWakeIntervalMs() const;
    uint8_t targetSampleFrames() const;
    void finalizeSample(uint32_t nowMs, PmsActions& actions);

    PmsConfig config_{};
    PmsStreamParser parser_{};
    PmsState state_ = PmsState::WarmingUp;
    uint32_t cycleStartMs_ = 0;
    uint32_t stateStartMs_ = 0;
    uint32_t reportReadyMs_ = 0;
    uint32_t lastSleepRetryMs_ = 0;
    bool hasSleepRetry_ = false;
    PmsFrame latestFrame_{};
    PmsFrame sampleBuf_[kMaxSampleFrames] = {};
    uint8_t sampleCount_ = 0;
    bool pendingReport_ = false;
    bool timedOut_ = false;
    uint8_t consecutiveTimeouts_ = 0;
    bool humidityInhibited_ = true;
    bool sawHighHumidity_ = false;
    uint8_t resumeStreak_ = 0;
    bool hasWokenOnce_ = false;
    bool pendingSleepCmd_ = false;
};

} // namespace pms7003

#endif // PMS_DUTY_CYCLE_H
