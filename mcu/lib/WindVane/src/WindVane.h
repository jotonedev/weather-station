#ifndef WIND_VANE_H
#define WIND_VANE_H

#ifdef ARDUINO

#include <Arduino.h>
#include <As5600Device.h>
#include <Sync.h>
#include <WindVaneState.h>
#include <Wire.h>
#include <atomic>
#include <freertos/FreeRTOS.h>
#include <freertos/semphr.h>

class WindVane {
  public:
    using StandstillQueryFn = bool (*)(void*);

    WindVane(TwoWire& wire, float calibrationOffset,
             uint32_t healthyDiagIntervalMs = as5600::kDefaultHealthyDiagIntervalMs);

    void setStandstillQuery(StandstillQueryFn fn, void* ctx);
    void initialize(uint8_t directionPin = AS5600_SW_DIRECTION_PIN,
                    uint8_t direction = AS5600_CLOCK_WISE);
    bool ready();

    // Run one polling step and return the next desired polling period in ms.
    uint32_t pollOnce(uint32_t activePeriodMs, uint32_t standstillPeriodMs);

    // Filtered angle in degrees [0.0, 360.0) and atomic interval snapshot (thread-safe)
    float getAngle();
    float getRawAngle();
    sensors::WindVaneSnapshot getSnapshotAndReset();
    uint32_t getLastHeartbeatMs();

  private:
    void update(uint32_t activePeriodMs, uint32_t standstillPeriodMs);

    As5600Device device_;
    bool hasPrevPoll_ = false;
    uint32_t prevPollMs_ = 0;
    StandstillQueryFn standstillFn_ = nullptr;
    void* standstillCtx_ = nullptr;
    std::atomic<bool> pollingActive_{false};

    mutable portMUX_TYPE spinlock_ = portMUX_INITIALIZER_UNLOCKED;
    sensors::WindVaneState state_;
};

#endif // ARDUINO

#endif // WIND_VANE_H
