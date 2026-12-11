#ifdef ARDUINO

#include "WindVane.h"

#include <algorithm>

WindVane::WindVane(TwoWire& wire, float calibrationOffset, uint32_t healthyDiagIntervalMs)
    : device_(wire, as5600::kConfLpm3, false, healthyDiagIntervalMs), state_(calibrationOffset) {}

void WindVane::setStandstillQuery(StandstillQueryFn fn, void* ctx) {
    standstillFn_ = fn;
    standstillCtx_ = ctx;
}

void WindVane::initialize(uint8_t directionPin, uint8_t direction) {
    device_.initialize(directionPin, direction);
    hasPrevPoll_ = false;
    prevPollMs_ = 0;
    pollingActive_.store(false, std::memory_order_release);
    const uint32_t nowMs = millis();
    CriticalSection lock(spinlock_);
    state_.reset(nowMs);
}

bool WindVane::ready() {
    if (pollingActive_.load(std::memory_order_acquire)) {
        CriticalSection lock(spinlock_);
        return state_.ready();
    }
    return device_.probeReady();
}

uint32_t WindVane::pollOnce(uint32_t activePeriodMs, uint32_t standstillPeriodMs) {
    pollingActive_.store(true, std::memory_order_release);
    update(activePeriodMs, standstillPeriodMs);
    const bool standstill = (standstillFn_ != nullptr) && standstillFn_(standstillCtx_);
    return sensors::WindVaneState::desiredPollPeriodMs(standstill, activePeriodMs,
                                                       standstillPeriodMs);
}

void WindVane::update(uint32_t activePeriodMs, uint32_t standstillPeriodMs) {
    const As5600Reading reading = device_.poll();
    const uint32_t maxElapsedMs = std::max(activePeriodMs, standstillPeriodMs);
    uint32_t elapsedMs = activePeriodMs;
    if (hasPrevPoll_) {
        elapsedMs = std::min<uint32_t>(reading.nowMs - prevPollMs_, maxElapsedMs);
    }
    prevPollMs_ = reading.nowMs;
    hasPrevPoll_ = true;

    sensors::WindVaneSample sample;
    sample.nowMs = reading.nowMs;
    sample.rawAngle = reading.rawAngle;
    sample.i2cOk = reading.i2cOk;
    sample.hasDiag = reading.hasDiag;
    sample.diagStatus = reading.diagStatus;
    sample.diagAgc = reading.diagAgc;
    sample.diagMagnitude = reading.diagMagnitude;
    sample.samplePeriodMs = elapsedMs;

    CriticalSection lock(spinlock_);
    state_.step(sample);
}

float WindVane::getAngle() {
    CriticalSection lock(spinlock_);
    return state_.angle();
}

float WindVane::getRawAngle() {
    CriticalSection lock(spinlock_);
    return state_.rawAngle();
}

sensors::WindVaneSnapshot WindVane::getSnapshotAndReset() {
    CriticalSection lock(spinlock_);
    return state_.getSnapshotAndReset();
}

uint32_t WindVane::getLastHeartbeatMs() {
    CriticalSection lock(spinlock_);
    return state_.lastHeartbeatMs();
}

#endif // ARDUINO
