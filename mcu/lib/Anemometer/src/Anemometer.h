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

class Anemometer {
  public:
    Anemometer(TwoWire& wire, float speedFactor,
               uint32_t healthyDiagIntervalMs = as5600::kDefaultHealthyDiagIntervalMs);

    void setBusMutex(SemaphoreHandle_t mutex);
    void initialize(uint8_t directionPin = AS5600_SW_DIRECTION_PIN,
                    uint8_t direction = AS5600_CLOCK_WISE);
    bool ready();

    // Run one polling step and return the next desired polling period in ms.
    uint32_t pollOnce(uint32_t activePeriodMs, uint32_t standstillPeriodMs);

    // Velocity & wind telemetry (thread-safe)
    float getRPM();
    float getWindSpeed();
    bool isStandstill() const;
    sensors::AnemometerSnapshot getSnapshotAndReset();
    uint8_t getLastStatus();
    uint32_t getLastHeartbeatMs();

  private:
    void update();

    As5600Device device_;
    std::atomic<bool> standstill_{false};
    std::atomic<bool> pollingActive_{false};

    mutable portMUX_TYPE spinlock_ = portMUX_INITIALIZER_UNLOCKED;
    sensors::AnemometerState state_;
};

#endif // ARDUINO

#endif // ANEMOMETER_H
