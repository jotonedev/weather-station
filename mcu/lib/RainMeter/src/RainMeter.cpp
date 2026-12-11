#ifdef ARDUINO

#include "RainMeter.h"

#include <Preferences.h>
#include <cstring>
#include <esp_attr.h>
#include <esp_rom_crc.h>

namespace {

constexpr uint32_t kRainRtcMagic = 0x5241494Eu; // "RAIN"

// Retained in RTC Slow SRAM across watchdog resets and software reboots without wearing flash.
struct RainRtcState {
    uint32_t magic;
    float minuteBins[60];
    float hourBins[24];
    uint16_t currentMinuteIdx;
    uint16_t currentHourIdx;
    float currentRainRate;
    uint32_t crc;
};

RTC_NOINIT_ATTR RainRtcState s_rtcRainState;

uint32_t computeRainRtcCrc(const RainRtcState& state) {
    return esp_rom_crc32_le(0, reinterpret_cast<const uint8_t*>(&state),
                            offsetof(RainRtcState, crc));
}

} // namespace

RainMeter::RainMeter(TwoWire& wire, float mmPerTip, uint32_t healthyDiagIntervalMs)
    : device_(wire, sensors::RainMeterLogic::kAs5600ConfActive, false, healthyDiagIntervalMs),
      logic_(mmPerTip) {}

RainMeter::~RainMeter() {
    stopTask();
}

void RainMeter::initialize(uint8_t directionPin, uint8_t direction) {
    device_.initialize(directionPin, direction);
    device_.setExpectedConf(sensors::RainMeterLogic::kAs5600ConfActive);

    sensors::RainCalibration cal;
    const bool hasCal = loadNvsCalibration(cal);

    sensors::RainRollingBins rtcBins;
    const bool validRtc = readRtcRollingBins(rtcBins);

    const uint32_t nowMs = millis();
    {
        CriticalSection lock(spinlock_);
        if (hasCal) {
            logic_.applyCalibration(cal);
        }
        logic_.reset(nowMs);
        if (validRtc) {
            logic_.loadRollingBins(rtcBins);
        } else {
            logic_.clearRollingBins();
        }
    }
    if (!validRtc) {
        saveRtcRollingBins(sensors::RainRollingBins{});
    }
}

bool RainMeter::ready() {
    if (taskHandle_.load(std::memory_order_acquire) != nullptr) {
        CriticalSection lock(spinlock_);
        return logic_.ready();
    }
    return device_.probeReady();
}

void RainMeter::taskTrampoline(void* arg) {
    auto* self = static_cast<RainMeter*>(arg);
    self->taskLoop();
}

bool RainMeter::startTask(uint32_t activePeriodMs, uint32_t restPeriodMs, UBaseType_t priority,
                          BaseType_t core) {
    if (activePeriodMs == 0u || restPeriodMs == 0u) {
        return false;
    }
    if (taskHandle_.load(std::memory_order_acquire) != nullptr) {
        return true;
    }
    activePeriodMs_ = activePeriodMs;
    restPeriodMs_ = restPeriodMs;
    currentPeriodMs_ = activePeriodMs_;
    TaskHandle_t created = nullptr;
    const BaseType_t res = xTaskCreatePinnedToCore(taskTrampoline, "RainMeterTask", 4096, this,
                                                   priority, &created, core);
    if (res == pdPASS) {
        taskHandle_.store(created, std::memory_order_release);
        return true;
    }
    return false;
}

void RainMeter::stopTask() {
    const TaskHandle_t handle = taskHandle_.exchange(nullptr, std::memory_order_acq_rel);
    if (handle != nullptr) {
        vTaskDelete(handle);
    }
}

void RainMeter::taskLoop() {
    currentPeriodMs_ = activePeriodMs_;
    bool wasResting = false;
    while (true) {
        update();
        bool resting = false;
        uint16_t desiredConf = sensors::RainMeterLogic::kAs5600ConfActive;
        uint32_t delayMs = activePeriodMs_;
        {
            CriticalSection lock(spinlock_);
            resting = logic_.isResting();
            desiredConf = logic_.desiredAs5600Conf();
            delayMs = logic_.desiredPollPeriodMs(activePeriodMs_, restPeriodMs_);
        }
        if (resting != wasResting) {
            wasResting = resting;
            // On I2C/mutex failure, As5600Device clears configVerified_ and sets needsDiag_ so the
            // next poll() automatically retries writing desiredConf.
            (void)device_.setExpectedConf(desiredConf);
        }
        vTaskDelay(pdMS_TO_TICKS(delayMs));
        currentPeriodMs_ = delayMs;
    }
}

void RainMeter::update() {
    const As5600Reading reading = device_.poll();
    sensors::RainMeterSample sample;
    sample.nowMs = reading.nowMs;
    sample.rawAngle = reading.rawAngle;
    sample.i2cOk = reading.i2cOk;
    sample.hasDiag = reading.hasDiag;
    sample.diagStatus = reading.diagStatus;
    sample.diagAgc = reading.diagAgc;
    sample.diagMagnitude = reading.diagMagnitude;
    sample.samplePeriodMs = currentPeriodMs_;

    sensors::RainMeterStepResult stepResult;
    sensors::RainRollingBins rtcBins;
    {
        CriticalSection lock(spinlock_);
        stepResult = logic_.step(sample);
        if (stepResult.saveRtcBins) {
            rtcBins = logic_.exportRollingBins();
        }
    }

    if (stepResult.saveRtcBins) {
        saveRtcRollingBins(rtcBins);
    }

    if (stepResult.saveCalibration) {
        saveNvsCalibration(stepResult.calibration);
    }
}

float RainMeter::getRainfall1h() {
    CriticalSection lock(spinlock_);
    return logic_.rainfall1h();
}

sensors::RainMeterSnapshot RainMeter::getSnapshotAndReset() {
    CriticalSection lock(spinlock_);
    return logic_.getSnapshotAndReset();
}

uint32_t RainMeter::getLastHeartbeatMs() {
    CriticalSection lock(spinlock_);
    return logic_.lastHeartbeatMs();
}

bool RainMeter::loadNvsCalibration(sensors::RainCalibration& out) {
    Preferences prefs;
    if (!prefs.begin("rainmeter", false)) {
        return false;
    }
    const bool isCal = prefs.getBool("cal", false);
    if (isCal) {
        out.rawReference = prefs.getUShort("rawRef", 0);
        out.restLeft = prefs.getInt("restL", 0);
        out.restRight = prefs.getInt("restR", 0);
    }
    prefs.end();
    return isCal;
}

void RainMeter::saveNvsCalibration(const sensors::RainCalibration& cal) {
    Preferences prefs;
    if (!prefs.begin("rainmeter", false)) {
        return;
    }
    prefs.putBool("cal", true);
    prefs.putUShort("rawRef", cal.rawReference);
    prefs.putInt("restL", cal.restLeft);
    prefs.putInt("restR", cal.restRight);
    prefs.end();
}

bool RainMeter::readRtcRollingBins(sensors::RainRollingBins& out) {
    if (s_rtcRainState.magic == kRainRtcMagic &&
        s_rtcRainState.crc == computeRainRtcCrc(s_rtcRainState) &&
        s_rtcRainState.currentMinuteIdx < 60 && s_rtcRainState.currentHourIdx < 24) {
        std::memcpy(out.minuteBins, s_rtcRainState.minuteBins, sizeof(out.minuteBins));
        std::memcpy(out.hourBins, s_rtcRainState.hourBins, sizeof(out.hourBins));
        out.currentMinuteIdx = s_rtcRainState.currentMinuteIdx;
        out.currentHourIdx = s_rtcRainState.currentHourIdx;
        out.currentRainRate = s_rtcRainState.currentRainRate;
        return true;
    }
    return false;
}

void RainMeter::saveRtcRollingBins(const sensors::RainRollingBins& bins) {
    s_rtcRainState.magic = kRainRtcMagic;
    std::memcpy(s_rtcRainState.minuteBins, bins.minuteBins, sizeof(s_rtcRainState.minuteBins));
    std::memcpy(s_rtcRainState.hourBins, bins.hourBins, sizeof(s_rtcRainState.hourBins));
    s_rtcRainState.currentMinuteIdx = bins.currentMinuteIdx;
    s_rtcRainState.currentHourIdx = bins.currentHourIdx;
    s_rtcRainState.currentRainRate = bins.currentRainRate;
    s_rtcRainState.crc = computeRainRtcCrc(s_rtcRainState);
}

#endif // ARDUINO
