#include "PmsDutyCycle.h"

#include <cmath>

namespace pms7003 {

void PmsDutyCycle::begin(uint32_t nowMs) {
    parser_.reset();
    cycleStartMs_ = nowMs;
    stateStartMs_ = nowMs;
    reportReadyMs_ = 0;
    lastSleepRetryMs_ = 0;
    hasSleepRetry_ = false;
    latestFrame_ = PmsFrame{};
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
        return;
    }
    if (humidityInhibited_) {
        if (humidityPct < config_.humidityResumePct) {
            humidityInhibited_ = false;
        }
    } else {
        if (humidityPct >= config_.humidityStopPct) {
            humidityInhibited_ = true;
        }
    }
}

bool PmsDutyCycle::humidityInhibited() const {
    return humidityInhibited_;
}

uint32_t PmsDutyCycle::currentWakeIntervalMs() const {
    return (consecutiveTimeouts_ >= kBackoffTimeoutThreshold) ? config_.disconnectedRetryMs
                                                              : config_.sampleIntervalMs;
}

PmsActions PmsDutyCycle::poll(uint32_t nowMs, const uint8_t* rxBytes, size_t rxLen) {
    PmsActions actions{};

    if (humidityInhibited_ && state_ != PmsState::Sleeping) {
        actions.sendSleep = true;
        actions.flushRx = true;
        parser_.reset();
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
