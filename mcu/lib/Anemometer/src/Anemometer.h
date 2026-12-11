#ifndef ANEMOMETER_H
#define ANEMOMETER_H

#ifdef ARDUINO

#include <AnemometerState.h>
#include <Arduino.h>
#include <As5600Device.h>
#include <Sync.h>
#include <Wire.h>
#include <atomic>
#include <freertos/FreeRTOS.h>
#include <freertos/semphr.h>
#include <freertos/task.h>

class Anemometer {
  public:
    using StandstillExitCallback = void (*)(void*);

    Anemometer(TwoWire& wire, float speedFactor,
               uint32_t healthyDiagIntervalMs = as5600::kDefaultHealthyDiagIntervalMs);
    ~Anemometer();

    void setBusMutex(SemaphoreHandle_t mutex);
    void setStandstillExitCallback(StandstillExitCallback cb, void* ctx);
    void initialize(uint8_t directionPin = AS5600_SW_DIRECTION_PIN,
                    uint8_t direction = AS5600_CLOCK_WISE);
    bool ready();

    // Background sampling task (pinned to Core 0 by default)
    bool startTask(uint32_t activePeriodMs, uint32_t standstillPeriodMs, UBaseType_t priority = 1,
                   BaseType_t core = 0);
    void stopTask();

    // Velocity & wind telemetry (thread-safe)
    float getRPM();
    float getWindSpeed();
    bool isStandstill() const;
    sensors::AnemometerSnapshot getSnapshotAndReset();
    uint32_t getLastHeartbeatMs();

  private:
    void update();

    As5600Device device_;
    uint32_t activePeriodMs_ = 0;
    uint32_t standstillPeriodMs_ = 0;
    std::atomic<bool> standstill_{false};
    StandstillExitCallback onWakeCb_ = nullptr;
    void* onWakeCtx_ = nullptr;

    std::atomic<TaskHandle_t> taskHandle_{nullptr};
    static void taskTrampoline(void* arg);
    void taskLoop();

    mutable portMUX_TYPE spinlock_ = portMUX_INITIALIZER_UNLOCKED;
    sensors::AnemometerState state_;
};

#endif // ARDUINO

#endif // ANEMOMETER_H
