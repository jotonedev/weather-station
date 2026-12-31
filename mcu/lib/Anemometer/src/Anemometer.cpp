#ifdef ARDUINO

#include "Anemometer.h"

Anemometer::Anemometer(TwoWire& wire, float speedFactor, uint32_t healthyDiagIntervalMs)
    : device_(wire, sensors::AnemometerState::kAs5600ConfActive, true, healthyDiagIntervalMs),
      state_(speedFactor) {}

void Anemometer::setBusMutex(SemaphoreHandle_t mutex) {
    device_.setBusMutex(mutex);
}

void Anemometer::initialize(uint8_t directionPin, uint8_t direction) {
    device_.initialize(directionPin, direction);
    (void)device_.setExpectedConf(sensors::AnemometerState::kAs5600ConfActive);
    standstill_.store(false, std::memory_order_release);
    pollingActive_.store(false, std::memory_order_release);
    const uint32_t nowMs = millis();
    CriticalSection lock(spinlock_);
    state_.reset(nowMs);
}

bool Anemometer::ready() {
    if (pollingActive_.load(std::memory_order_acquire)) {
        CriticalSection lock(spinlock_);
        return state_.ready();
    }
    return device_.probeReady();
}

uint32_t Anemometer::pollOnce(uint32_t activePeriodMs, uint32_t standstillPeriodMs) {
    pollingActive_.store(true, std::memory_order_release);
    update();
    CriticalSection lock(spinlock_);
    return state_.desiredPollPeriodMs(activePeriodMs, standstillPeriodMs);
}

void Anemometer::update() {
    const As5600Reading reading = device_.poll();
    sensors::AnemometerSample sample;
    sample.nowMs = reading.nowMs;
    sample.nowUs = reading.nowUs;
    sample.rawAngle = reading.rawAngle;
    sample.i2cOk = reading.i2cOk;
    sample.hasDiag = reading.hasDiag;
    sample.diagStatus = reading.diagStatus;
    sample.diagAgc = reading.diagAgc;
    sample.diagMagnitude = reading.diagMagnitude;

    bool newStandstill = false;
    uint16_t desiredConf = sensors::AnemometerState::kAs5600ConfActive;
    {
        CriticalSection lock(spinlock_);
        state_.step(sample);
        newStandstill = state_.isStandstill();
        desiredConf = state_.desiredAs5600Conf();
    }

    const bool prevStandstill = standstill_.exchange(newStandstill, std::memory_order_acq_rel);
    if (newStandstill != prevStandstill) {
        // On I2C/mutex failure, As5600Device clears configVerified_ and sets needsDiag_ so the
        // next poll() automatically retries writing desiredConf.
        (void)device_.setExpectedConf(desiredConf);
    }
}

bool Anemometer::isStandstill() const {
    return standstill_.load(std::memory_order_acquire);
}

float Anemometer::getRPM() {
    CriticalSection lock(spinlock_);
    return state_.rpm();
}

float Anemometer::getWindSpeed() {
    CriticalSection lock(spinlock_);
    return state_.windSpeed();
}

sensors::AnemometerSnapshot Anemometer::getSnapshotAndReset() {
    CriticalSection lock(spinlock_);
    return state_.getSnapshotAndReset();
}

uint8_t Anemometer::getLastStatus() {
    CriticalSection lock(spinlock_);
    return state_.lastStatus();
}

uint32_t Anemometer::getLastHeartbeatMs() {
    CriticalSection lock(spinlock_);
    return state_.lastHeartbeatMs();
}

#endif // ARDUINO
