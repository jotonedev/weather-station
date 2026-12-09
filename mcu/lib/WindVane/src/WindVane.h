#ifndef WIND_VANE_H
#define WIND_VANE_H

#ifdef ARDUINO

#include <Arduino.h>
#include <As5600Device.h>
#include <Sync.h>
#include <WindVaneState.h>
#include <Wire.h>
#include <freertos/FreeRTOS.h>
#include <freertos/semphr.h>
#include <freertos/task.h>

class WindVane {
  public:
    WindVane(TwoWire& wire, float calibrationOffset);
    ~WindVane();

    void initialize(uint8_t directionPin = AS5600_SW_DIRECTION_PIN,
                    uint8_t direction = AS5600_CLOCK_WISE);
    bool ready();

    // Background sampling task (pinned to Core 0 by default, 1 Hz default)
    bool startTask(uint32_t samplePeriodMs = 1000, UBaseType_t priority = 1, BaseType_t core = 0);
    void stopTask();

    // Filtered angle in degrees [0.0, 360.0) and atomic interval snapshot (thread-safe)
    float getAngle();
    float getRawAngle();
    sensors::WindVaneSnapshot getSnapshotAndReset();
    uint32_t getLastHeartbeatMs();

  private:
    void update();

    As5600Device device_;
    uint32_t samplePeriodMs_ = 1000;

    TaskHandle_t taskHandle_ = nullptr;
    static void taskTrampoline(void* arg);
    void taskLoop(uint32_t samplePeriodMs);

    mutable portMUX_TYPE spinlock_ = portMUX_INITIALIZER_UNLOCKED;
    sensors::WindVaneState state_;
};

#endif // ARDUINO

#endif // WIND_VANE_H
