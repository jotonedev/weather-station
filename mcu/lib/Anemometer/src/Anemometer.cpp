#ifdef ARDUINO

#include "Anemometer.h"

Anemometer::Anemometer(TwoWire& wire, float speedFactor, uint32_t healthyDiagIntervalMs)
    : device_(wire, sensors::AnemometerState::kAs5600ConfActive, true, healthyDiagIntervalMs),
      state_(speedFactor) {}

Anemometer::~Anemometer() {
    stopTask();
}

void Anemometer::setBusMutex(SemaphoreHandle_t mutex) {
    device_.setBusMutex(mutex);
}

void Anemometer::setStandstillExitCallback(StandstillExitCallback cb, void* ctx) {
    onWakeCb_ = cb;
    onWakeCtx_ = ctx;
}

void Anemometer::initialize(uint8_t directionPin, uint8_t direction) {
    device_.initialize(directionPin, direction);
    device_.setExpectedConf(sensors::AnemometerState::kAs5600ConfActive);
    standstill_.store(false, std::memory_order_release);
    const uint32_t nowMs = millis();
    CriticalSection lock(spinlock_);
    state_.reset(nowMs);
}

bool Anemometer::ready() {
    if (taskHandle_.load(std::memory_order_acquire) != nullptr) {
        CriticalSection lock(spinlock_);
        return state_.ready();
    }
    return device_.probeReady();
}

void Anemometer::taskTrampoline(void* arg) {
    auto* self = static_cast<Anemometer*>(arg);
    self->taskLoop();
}

bool Anemometer::startTask(uint32_t activePeriodMs, uint32_t standstillPeriodMs,
                           UBaseType_t priority, BaseType_t core) {
    if (activePeriodMs == 0u || standstillPeriodMs == 0u) {
        return false;
    }
    if (taskHandle_.load(std::memory_order_acquire) != nullptr) {
        return true;
    }
    activePeriodMs_ = activePeriodMs;
    standstillPeriodMs_ = standstillPeriodMs;
    TaskHandle_t created = nullptr;
    const BaseType_t res = xTaskCreatePinnedToCore(taskTrampoline, "AnemometerTask", 4096, this,
                                                   priority, &created, core);
    if (res == pdPASS) {
        taskHandle_.store(created, std::memory_order_release);
        return true;
    }
    return false;
}

void Anemometer::stopTask() {
    const TaskHandle_t handle = taskHandle_.exchange(nullptr, std::memory_order_acq_rel);
    if (handle != nullptr) {
        vTaskDelete(handle);
    }
}

void Anemometer::taskLoop() {
    TickType_t xLastWakeTime = xTaskGetTickCount();
    bool wasStandstill = false;
    while (true) {
        update();
        bool standstill = false;
        uint32_t pollPeriodMs = activePeriodMs_;
        {
            CriticalSection lock(spinlock_);
            standstill = state_.isStandstill();
            pollPeriodMs = state_.desiredPollPeriodMs(activePeriodMs_, standstillPeriodMs_);
        }
        if (standstill) {
            wasStandstill = true;
            vTaskDelay(pdMS_TO_TICKS(pollPeriodMs));
        } else {
            if (wasStandstill) {
                wasStandstill = false;
                xLastWakeTime = xTaskGetTickCount();
            }
            vTaskDelayUntil(&xLastWakeTime, pdMS_TO_TICKS(pollPeriodMs));
        }
    }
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
        if (!newStandstill && onWakeCb_ != nullptr) {
            onWakeCb_(onWakeCtx_);
        }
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

uint32_t Anemometer::getLastHeartbeatMs() {
    CriticalSection lock(spinlock_);
    return state_.lastHeartbeatMs();
}

#endif // ARDUINO
