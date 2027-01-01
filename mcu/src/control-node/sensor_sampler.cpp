#include "sensor_sampler.h"

#include <Wire.h>

#include "SoftTwoWire.h"
#include "boot_watchdog.h"
#include "constants.h"
#include "debug_log.h"

namespace {

uint8_t envBusFailures = 0;

} // namespace

void recoverWireBus() {
    Wire.end();
    recoverI2cBusPins(ANEMOMETER_SDA_PIN, ANEMOMETER_SCL_PIN, true);
    const bool ok = Wire.begin(ANEMOMETER_SDA_PIN, ANEMOMETER_SCL_PIN, I2C_CLOCK_HZ);
    if (ok) {
        Wire.setTimeOut(I2C_TIMEOUT_MS);
    } else {
        DBG_PRINTLN("[ERROR] Wire.begin() failed during bus recovery");
    }
    enableI2cSleepPullups(ANEMOMETER_SDA_PIN, ANEMOMETER_SCL_PIN);
}

void recoverRainBus() {
    Wire1.end();
    recoverI2cBusPins(RAIN_METER_SDA_PIN, RAIN_METER_SCL_PIN, true);
    const bool ok = Wire1.begin(RAIN_METER_SDA_PIN, RAIN_METER_SCL_PIN, I2C_CLOCK_HZ);
    if (ok) {
        Wire1.setTimeOut(I2C_TIMEOUT_MS);
    } else {
        DBG_PRINTLN("[ERROR] Wire1.begin() failed during bus recovery");
    }
    enableI2cSleepPullups(RAIN_METER_SDA_PIN, RAIN_METER_SCL_PIN);
}

void recoverEnvBus(SoftTwoWire& envBus) {
    envBus.end();
    if (!envBus.beginSoftwareI2C()) {
        DBG_PRINTLN("[WARN] Env SoftTwoWire bus still busy after recovery");
    }
}

WeatherData sampleAllSensors(uint32_t nowMs, Anemometer& anemometer, WindVane& windVane,
                             RainMeter& rainMeter, Adafruit_AHTX0& aht, Adafruit_BMP085& bmp180,
                             SoftTwoWire& envBus, aht20::TemperatureJumpGuard& tempGuard,
                             Pms7003Driver& pms, const ARQ::ARQ& arq,
                             const ARQ::TxLinkController& txLink, bool& sampledHasPms) {
    WeatherData reading = {};
    reading.windData.windSpeed = weather::kInvalidUint16;
    reading.windData.windGust = weather::kInvalidUint16;
    reading.windData.windAngle = weather::kInvalidUint16;
    reading.windData.anemometerMagnetStatus = {weather::kInvalidMagnetStatus, 0, 0};
    reading.windData.windVaneMagnetStatus = {weather::kInvalidMagnetStatus, 0, 0};
    reading.airData.temperature = weather::kInvalidTemperature;
    reading.airData.humidity = weather::kInvalidUint16;
    reading.airData.pressure = weather::kInvalidUint16;
    reading.rainData.rainfall_1h = weather::kInvalidUint16;
    reading.rainData.rainfall_24h = weather::kInvalidUint16;
    reading.rainData.rainRate = weather::kInvalidUint16;
    reading.rainData.magnetStatus = {weather::kInvalidMagnetStatus, 0, 0};
    reading.airQualityData.pm1_0 = weather::kInvalidUint16;
    reading.airQualityData.pm2_5 = weather::kInvalidUint16;
    reading.airQualityData.pm10_0 = weather::kInvalidUint16;

    const sensors::AnemometerSnapshot anemo = anemometer.getSnapshotAndReset();
    reading.windData.anemometerMagnetStatus = {
        anemo.lastStatus,
        anemo.lastAgc,
        anemo.agcVariance,
    };
    if (anemo.ready) {
        reading.windData.windSpeed = weather::encodeWindSpeed(anemo.meanWindSpeed);
        reading.windData.windGust = weather::encodeWindSpeed(anemo.gustWindSpeed);
    }

    const sensors::WindVaneSnapshot vane = windVane.getSnapshotAndReset();
    reading.windData.windVaneMagnetStatus = {
        vane.lastStatus,
        vane.lastAgc,
        vane.agcVariance,
    };
    if (vane.ready) {
        reading.windData.windAngle = weather::encodeWindAngle(vane.angle);
    }

    bool envReadOk = false;
    bool ahtReadOk = false;
    float ahtHumidityPct = 0.0f;
    if (!aht.isOk()) {
        aht.begin(&envBus);
    }
    if (aht.isOk()) {
        aht20::Aht20Reading ahtReading;
        bool readOk = aht.read(ahtReading);
        if (readOk && tempGuard.needsResetAndRetry(ahtReading.temperatureC, nowMs)) {
            DBG_PRINTF("[WARN] AHT20 temperature jump/bound (%.1f C); issuing soft reset\n",
                       ahtReading.temperatureC);
            readOk = aht.softReset() && aht.read(ahtReading);
        }
        if (readOk && tempGuard.accept(ahtReading.temperatureC, nowMs)) {
            reading.airData.temperature = weather::encodeTemperature(ahtReading.temperatureC);
            reading.airData.humidity = weather::encodeHumidity(ahtReading.humidityPct);
            ahtHumidityPct = ahtReading.humidityPct;
            ahtReadOk = true;
            envReadOk = true;
        }
    }
    pms.updateHumidity(ahtHumidityPct, ahtReadOk);

    if (!bmp180.isOk()) {
        bmp180.begin(BMP085_ULTRAHIGHRES, &envBus);
    }
    if (bmp180.isOk()) {
        int32_t pascal = 0;
        if (bmp180.readPressurePa(pascal)) {
            reading.airData.pressure = weather::encodePressure(static_cast<float>(pascal) / 100.0f);
            envReadOk = true;
        }
    }

    if (envReadOk) {
        envBusFailures = 0;
    } else {
        envBusFailures++;
        if (envBusFailures >= I2C_RECOVERY_FAIL_THRESHOLD) {
            recoverEnvBus(envBus);
            envBusFailures = 0;
        }
    }

    const sensors::RainMeterSnapshot rain = rainMeter.getSnapshotAndReset();
    reading.rainData.magnetStatus = rain.rainData.magnetStatus;
    if (rain.ready && !rain.jammed && rain.calibrated) {
        reading.rainData.rainfall_1h = rain.rainData.rainfall_1h;
        reading.rainData.rainfall_24h = rain.rainData.rainfall_24h;
        reading.rainData.rainRate = rain.rainData.rainRate;
    }

    sampledHasPms = false;
    if (pms.hasPendingReport(nowMs)) {
        const pms7003::PmsFrame& frame = pms.latestFrame();
        reading.airQualityData.pm1_0 = frame.pm1_0_ae;
        reading.airQualityData.pm2_5 = frame.pm2_5_ae;
        reading.airQualityData.pm10_0 = frame.pm10_0_ae;
        sampledHasPms = true;
    }

    uint8_t healthFlags = 0;
    if (aht.isOk()) {
        healthFlags |= weather::kHealthFlagAhtOk;
    }
    if (bmp180.isOk()) {
        healthFlags |= weather::kHealthFlagBmpOk;
    }
    if (rain.calibrated) {
        healthFlags |= weather::kHealthFlagRainCalibrated;
    }
    if (rain.jammed) {
        healthFlags |= weather::kHealthFlagRainJammed;
    }
    if (pms.timedOut()) {
        healthFlags |= weather::kHealthFlagPmsTimeout;
    }
    if (pms.humidityInhibited()) {
        healthFlags |= weather::kHealthFlagPmsHumidityInhibited;
    }
    if (!isPowerManagementOk()) {
        healthFlags |= weather::kHealthFlagPmFault;
    }

    const uint32_t boots = nodeWatchdog().bootCount();
    const bool hasAck = txLink.lastDelivered();
    reading.health.flags = healthFlags;
    reading.health.resetReason = nodeWatchdog().lastResetReason();
    reading.health.bootCount = (boots > 0xFFFFuL) ? 0xFFFFu : static_cast<uint16_t>(boots);
    reading.health.lastAckRssi = hasAck ? arq.getLastRSSI() : 0;
    reading.health.lastAckLqi = hasAck ? arq.getLastLQI() : weather::kInvalidLqi;

    return reading;
}
