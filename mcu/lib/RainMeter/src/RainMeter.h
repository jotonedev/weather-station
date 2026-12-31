#ifndef RAIN_METER_H
#define RAIN_METER_H

#ifdef ARDUINO

#include <Arduino.h>
#include <As5600Device.h>
#include <RainMeterLogic.h>
#include <Sync.h>
#include <Weather.h>
#include <Wire.h>
#include <atomic>
#include <freertos/FreeRTOS.h>
#include <freertos/semphr.h>

class RainMeter {
  public:
    /**
     * @brief Construct a new Rain Meter object.
     * @param wire Reference to TwoWire or SoftTwoWire bus.
     * @param mmPerTip Rain volume per tip in mm.
     */
    RainMeter(TwoWire& wire, float mmPerTip,
              uint32_t healthyDiagIntervalMs = as5600::kDefaultHealthyDiagIntervalMs);

    void initialize(uint8_t directionPin = AS5600_SW_DIRECTION_PIN,
                    uint8_t direction = AS5600_CLOCK_WISE);
    bool ready();

    // Run one polling step and return the next desired polling period in ms.
    uint32_t pollOnce(uint32_t activePeriodMs, uint32_t restPeriodMs);

    // Telemetry & atomic interval snapshot (thread-safe)
    float getRainfall1h();
    sensors::RainMeterSnapshot getSnapshotAndReset();
    sensors::RainMeterDebugInfo getDebugInfo();
    uint8_t getLastStatus();
    uint32_t getLastHeartbeatMs();

  private:
    void update();

    As5600Device device_;
    uint32_t currentPeriodMs_ = 0;
    bool wasResting_ = false;
    std::atomic<bool> pollingActive_{false};

    mutable portMUX_TYPE spinlock_ = portMUX_INITIALIZER_UNLOCKED;
    sensors::RainMeterLogic logic_;

    bool loadNvsCalibration(sensors::RainCalibration& out);
    void saveNvsCalibration(const sensors::RainCalibration& cal);
    bool readRtcRollingBins(sensors::RainRollingBins& out);
    void saveRtcRollingBins(const sensors::RainRollingBins& bins);
};

#endif // ARDUINO

#endif // RAIN_METER_H
