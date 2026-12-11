#ifdef ARDUINO

#include "WindVane.h"

#include <algorithm>

WindVane::WindVane(TwoWire& wire, float calibrationOffset, uint32_t healthyDiagIntervalMs)
    : device_(wire, as5600::kConfLpm3, false, healthyDiagIntervalMs), state_(calibrationOffset) {}

WindVane::~WindVane() {
    stopTask();
}

void WindVane::setStandstillQuery(StandstillQueryFn fn, void* ctx) {
    standstillFn_ = fn;
    standstillCtx_ = ctx;
}

void WindVane::initialize(uint8_t directionPin, uint8_t direction) {
    device_.initialize(directionPin, direction);
    hasPrevPoll_ = false;
    prevPollMs_ = 0;
    const uint32_t nowMs = millis();
    CriticalSection lock(spinlock_);
    state_.reset(nowMs);
}

bool WindVane::ready() {
    if (taskHandle_.load(std::memory_order_acquire) != nullptr) {
        CriticalSection lock(spinlock_);
        return state_.ready();
    }
    return device_.probeReady();
}

void WindVane::taskTrampoline(void* arg) {
    auto* self = static_cast<WindVane*>(arg);
    self->taskLoop();
}

bool WindVane::startTask(uint32_t activePeriodMs, uint32_t standstillPeriodMs, UBaseType_t priority,
                         BaseType_t core) {
    if (activePeriodMs == 0u || standstillPeriodMs == 0u) {
        return false;
    }
    if (taskHandle_.load(std::memory_order_acquire) != nullptr) {
        return true;
    }
    activePeriodMs_ = activePeriodMs;
    standstillPeriodMs_ = standstillPeriodMs;
    TaskHandle_t created = nullptr;
    const BaseType_t res = xTaskCreatePinnedToCore(taskTrampoline, "WindVaneTask", 4096, this,
                                                   priority, &created, core);
    if (res == pdPASS) {
        taskHandle_.store(created, std::memory_order_release);
        return true;
    }
    return false;
}

void WindVane::stopTask() {
    const TaskHandle_t handle = taskHandle_.exchange(nullptr, std::memory_order_acq_rel);
    if (handle != nullptr) {
        vTaskDelete(handle);
    }
}

void WindVane::notifyWake() {
    const TaskHandle_t handle = taskHandle_.load(std::memory_order_acquire);
    if (handle != nullptr) {
        xTaskNotifyGive(handle);
    }
}

void WindVane::taskLoop() {
    while (true) {
        update();
        const bool standstill = (standstillFn_ != nullptr) && standstillFn_(standstillCtx_);
        const uint32_t periodMs = sensors::WindVaneState::desiredPollPeriodMs(
            standstill, activePeriodMs_, standstillPeriodMs_);
        (void)ulTaskNotifyTake(pdTRUE, pdMS_TO_TICKS(periodMs));
    }
}

void WindVane::update() {
    const As5600Reading reading = device_.poll();
    const uint32_t maxElapsedMs = std::max(activePeriodMs_, standstillPeriodMs_);
    uint32_t elapsedMs = activePeriodMs_;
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
