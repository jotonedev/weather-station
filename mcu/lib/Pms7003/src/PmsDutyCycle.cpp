#include "PmsDutyCycle.h"

#include <algorithm>
#include <cmath>

namespace pms7003 {

namespace {

uint16_t medianU16(uint16_t* values, uint8_t count) {
    std::sort(values, values + count);
    const auto mid = static_cast<uint8_t>(count / 2u);
    if ((count % 2u) == 1u) {
        return values[mid];
    }
    const uint32_t sum = static_cast<uint32_t>(values[mid - 1u]) + values[mid];
    return static_cast<uint16_t>((sum + 1u) / 2u);
}

template <typename FieldPtr>
uint16_t medianField(const PmsFrame* frames, uint8_t count, FieldPtr field) {
    uint16_t values[PmsDutyCycle::kMaxSampleFrames] = {};
    for (uint8_t i = 0; i < count; ++i) {
        values[i] = frames[i].*field;
    }
    return medianU16(values, count);
}

} // namespace

void PmsDutyCycle::begin(uint32_t nowMs) {
    parser_.reset();
    cycleStartMs_ = nowMs;
    stateStartMs_ = nowMs;
    reportReadyMs_ = 0;
    lastSleepRetryMs_ = 0;
    hasSleepRetry_ = false;
    latestFrame_ = PmsFrame{};
    sampleCount_ = 0;
    pendingReport_ = false;
    timedOut_ = false;
    consecutiveTimeouts_ = 0;
    if (humidityInhibited_) {
        state_ = PmsState::Sleeping;
        hasWokenOnce_ = false;
        pendingSleepCmd_ = true;
    } else {
        state_ = PmsState::WarmingUp;
        hasWokenOnce_ = true;
        pendingSleepCmd_ = false;
    }
}

void PmsDutyCycle::updateHumidity(float humidityPct, bool valid) {
    if (!valid || std::isnan(humidityPct)) {
        humidityInhibited_ = true;
        sawHighHumidity_ = true;
        resumeStreak_ = 0;
        return;
    }
    if (humidityInhibited_) {
        if (humidityPct < config_.humidityResumePct) {
            if (!sawHighHumidity_) {
                humidityInhibited_ = false;
                resumeStreak_ = 0;
                return;
            }
            const uint8_t required = std::max<uint8_t>(1u, config_.humidityResumeReadings);
            if (resumeStreak_ < required) {
                ++resumeStreak_;
            }
            if (resumeStreak_ >= required) {
                humidityInhibited_ = false;
                resumeStreak_ = 0;
            }
        } else {
            resumeStreak_ = 0;
        }
    } else if (humidityPct >= config_.humidityStopPct) {
        humidityInhibited_ = true;
        sawHighHumidity_ = true;
        resumeStreak_ = 0;
    }
}

bool PmsDutyCycle::humidityInhibited() const {
    return humidityInhibited_;
}

uint32_t PmsDutyCycle::currentWakeIntervalMs() const {
    return (consecutiveTimeouts_ >= kBackoffTimeoutThreshold) ? config_.disconnectedRetryMs
                                                              : config_.sampleIntervalMs;
}

uint8_t PmsDutyCycle::targetSampleFrames() const {
    return std::clamp<uint8_t>(config_.sampleFrames, 1u, kMaxSampleFrames);
}

void PmsDutyCycle::finalizeSample(uint32_t nowMs, PmsActions& actions) {
    PmsFrame result{};
    result.pm1_0_sp = medianField(sampleBuf_, sampleCount_, &PmsFrame::pm1_0_sp);
    result.pm2_5_sp = medianField(sampleBuf_, sampleCount_, &PmsFrame::pm2_5_sp);
    result.pm10_0_sp = medianField(sampleBuf_, sampleCount_, &PmsFrame::pm10_0_sp);
    result.pm1_0_ae = medianField(sampleBuf_, sampleCount_, &PmsFrame::pm1_0_ae);
    result.pm2_5_ae = medianField(sampleBuf_, sampleCount_, &PmsFrame::pm2_5_ae);
    result.pm10_0_ae = medianField(sampleBuf_, sampleCount_, &PmsFrame::pm10_0_ae);
    result.rawGt0_3 = medianField(sampleBuf_, sampleCount_, &PmsFrame::rawGt0_3);
    result.rawGt0_5 = medianField(sampleBuf_, sampleCount_, &PmsFrame::rawGt0_5);
    result.rawGt1_0 = medianField(sampleBuf_, sampleCount_, &PmsFrame::rawGt1_0);
    result.rawGt2_5 = medianField(sampleBuf_, sampleCount_, &PmsFrame::rawGt2_5);
    result.rawGt5_0 = medianField(sampleBuf_, sampleCount_, &PmsFrame::rawGt5_0);
    result.rawGt10_0 = medianField(sampleBuf_, sampleCount_, &PmsFrame::rawGt10_0);
    result.version = sampleBuf_[sampleCount_ - 1u].version;

    latestFrame_ = result;
    sampleCount_ = 0;
    pendingReport_ = true;
    reportReadyMs_ = nowMs;
    timedOut_ = false;
    consecutiveTimeouts_ = 0;
    actions.sendSleep = true;
    actions.flushRx = true;
    parser_.reset();
    lastSleepRetryMs_ = nowMs;
    hasSleepRetry_ = true;
    state_ = PmsState::Sleeping;
}

PmsActions PmsDutyCycle::poll(uint32_t nowMs, const uint8_t* rxBytes, size_t rxLen) {
    PmsActions actions{};

    if (humidityInhibited_ && state_ != PmsState::Sleeping) {
        actions.sendSleep = true;
        actions.flushRx = true;
        parser_.reset();
        sampleCount_ = 0;
        lastSleepRetryMs_ = nowMs;
        hasSleepRetry_ = true;
        pendingSleepCmd_ = false;
        state_ = PmsState::Sleeping;
        return actions;
    }

    switch (state_) {
    case PmsState::Sleeping: {
        if (pendingSleepCmd_) {
            actions.sendSleep = true;
            actions.flushRx = true;
            lastSleepRetryMs_ = nowMs;
            hasSleepRetry_ = true;
            pendingSleepCmd_ = false;
            return actions;
        }
        if (rxLen > 0u &&
            (!hasSleepRetry_ || (nowMs - lastSleepRetryMs_ >= config_.sleepRetryMs))) {
            actions.warnActiveInSleep = true;
            actions.sendSleep = true;
            lastSleepRetryMs_ = nowMs;
            hasSleepRetry_ = true;
        }
        if (!humidityInhibited_ &&
            (!hasWokenOnce_ || (nowMs - cycleStartMs_ >= currentWakeIntervalMs()))) {
            cycleStartMs_ = nowMs;
            stateStartMs_ = nowMs;
            hasWokenOnce_ = true;
            actions.flushRx = true;
            actions.sendWakeUp = true;
            parser_.reset();
            state_ = PmsState::WarmingUp;
        }
        break;
    }

    case PmsState::WarmingUp:
        if (nowMs - stateStartMs_ >= config_.warmupMs) {
            actions.flushRx = true;
            parser_.reset();
            sampleCount_ = 0;
            stateStartMs_ = nowMs;
            state_ = PmsState::Reading;
        }
        break;

    case PmsState::Reading: {
        const uint8_t targetFrames = targetSampleFrames();
        PmsFrame frame{};
        if (rxBytes != nullptr) {
            for (size_t i = 0; i < rxLen; ++i) {
                if (parser_.feed(rxBytes[i], frame)) {
                    sampleBuf_[sampleCount_++] = frame;
                    if (sampleCount_ >= targetFrames) {
                        finalizeSample(nowMs, actions);
                        return actions;
                    }
                }
            }
        }
        if (nowMs - stateStartMs_ >= config_.readTimeoutMs) {
            if (sampleCount_ > 0u) {
                finalizeSample(nowMs, actions);
                return actions;
            }
            actions.warnReadTimeout = true;
            timedOut_ = true;
            if (consecutiveTimeouts_ < 0xFFu) {
                ++consecutiveTimeouts_;
            }
            actions.sendSleep = true;
            actions.flushRx = true;
            parser_.reset();
            lastSleepRetryMs_ = nowMs;
            hasSleepRetry_ = true;
            state_ = PmsState::Sleeping;
        }
        break;
    }
    }

    return actions;
}

bool PmsDutyCycle::hasPendingReport(uint32_t nowMs) {
    if (pendingReport_ && (nowMs - reportReadyMs_ >= config_.reportExpiryMs)) {
        pendingReport_ = false;
    }
    return pendingReport_;
}

const PmsFrame& PmsDutyCycle::latestFrame() const {
    return latestFrame_;
}

void PmsDutyCycle::markReportDelivered() {
    pendingReport_ = false;
}

PmsState PmsDutyCycle::state() const {
    return state_;
}

uint32_t PmsDutyCycle::nextEventDelayMs(uint32_t nowMs) const {
    if (humidityInhibited_) {
        if (state_ != PmsState::Sleeping || pendingSleepCmd_) {
            return 0u;
        }
        return config_.sampleIntervalMs;
    }

    switch (state_) {
    case PmsState::Sleeping: {
        if (pendingSleepCmd_ || !hasWokenOnce_) {
            return 0u;
        }
        const uint32_t wakeIntervalMs = currentWakeIntervalMs();
        const uint32_t elapsedMs = nowMs - cycleStartMs_;
        return (elapsedMs >= wakeIntervalMs) ? 0u : (wakeIntervalMs - elapsedMs);
    }

    case PmsState::WarmingUp: {
        const uint32_t elapsedMs = nowMs - stateStartMs_;
        return (elapsedMs >= config_.warmupMs) ? 0u : (config_.warmupMs - elapsedMs);
    }

    case PmsState::Reading: {
        const uint32_t elapsedMs = nowMs - stateStartMs_;
        if (elapsedMs >= config_.readTimeoutMs) {
            return 0u;
        }
        const uint32_t remainingMs = config_.readTimeoutMs - elapsedMs;
        return (remainingMs < 50u) ? remainingMs : 50u;
    }
    }

    return 0u;
}

bool PmsDutyCycle::timedOut() const {
    return timedOut_;
}

const PmsStreamParser& PmsDutyCycle::parser() const {
    return parser_;
}

} // namespace pms7003
