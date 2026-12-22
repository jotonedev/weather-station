#include "PmsDutyCycle.h"

namespace pms7003 {

void PmsDutyCycle::begin(uint32_t nowMs) {
    parser_.reset();
    state_ = PmsState::WarmingUp;
    cycleStartMs_ = nowMs;
    stateStartMs_ = nowMs;
    reportReadyMs_ = 0;
    lastSleepRetryMs_ = 0;
    hasSleepRetry_ = false;
    readStartErrorCount_ = 0;
    latestFrame_ = PmsFrame{};
    pendingReport_ = false;
    timedOut_ = false;
    consecutiveTimeouts_ = 0;
    hadError_ = false;
    lastErrorCode_ = 0;
}

uint32_t PmsDutyCycle::currentWakeIntervalMs() const {
    return (consecutiveTimeouts_ >= kBackoffTimeoutThreshold) ? config_.disconnectedRetryMs
                                                              : config_.sampleIntervalMs;
}

PmsActions PmsDutyCycle::poll(uint32_t nowMs, const uint8_t* rxBytes, size_t rxLen) {
    PmsActions actions{};

    switch (state_) {
    case PmsState::Sleeping: {
        if (rxLen > 0u &&
            (!hasSleepRetry_ || (nowMs - lastSleepRetryMs_ >= config_.sleepRetryMs))) {
            actions.warnActiveInSleep = true;
            actions.sendSleep = true;
            lastSleepRetryMs_ = nowMs;
            hasSleepRetry_ = true;
        }
        if (nowMs - cycleStartMs_ >= currentWakeIntervalMs()) {
            cycleStartMs_ = nowMs;
            stateStartMs_ = nowMs;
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
            readStartErrorCount_ = parser_.sensorErrorCount();
            stateStartMs_ = nowMs;
            state_ = PmsState::Reading;
        }
        break;

    case PmsState::Reading: {
        PmsFrame frame{};
        if (rxBytes != nullptr) {
            for (size_t i = 0; i < rxLen; ++i) {
                if (parser_.feed(rxBytes[i], frame)) {
                    latestFrame_ = frame;
                    pendingReport_ = true;
                    reportReadyMs_ = nowMs;
                    timedOut_ = false;
                    consecutiveTimeouts_ = 0;
                    hadError_ = (parser_.sensorErrorCount() != readStartErrorCount_);
                    lastErrorCode_ = hadError_ ? parser_.lastErrorCode() : 0u;
                    actions.sendSleep = true;
                    actions.flushRx = true;
                    parser_.reset();
                    lastSleepRetryMs_ = nowMs;
                    hasSleepRetry_ = true;
                    state_ = PmsState::Sleeping;
                    return actions;
                }
            }
        }
        if (nowMs - stateStartMs_ >= config_.readTimeoutMs) {
            actions.warnReadTimeout = true;
            timedOut_ = true;
            if (consecutiveTimeouts_ < 0xFFu) {
                ++consecutiveTimeouts_;
            }
            hadError_ = (parser_.sensorErrorCount() != readStartErrorCount_);
            lastErrorCode_ = hadError_ ? parser_.lastErrorCode() : 0u;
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
    switch (state_) {
    case PmsState::Sleeping: {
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

bool PmsDutyCycle::hadError() const {
    return hadError_;
}

uint8_t PmsDutyCycle::lastErrorCode() const {
    return lastErrorCode_;
}

const PmsStreamParser& PmsDutyCycle::parser() const {
    return parser_;
}

} // namespace pms7003
