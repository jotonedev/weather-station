#include "node_telemetry.h"

#include <Arduino.h>
#include <cstdio>
#ifdef ESP_PLATFORM
#include <esp_pm.h>
#endif

#include <ARQ.h>
#include <Adafruit_AHTX0.h>
#include <Adafruit_BMP085.h>
#include <Anemometer.h>
#include <PMS.h>
#include <RainMeter.h>
#include <TxLink.h>
#include <WindVane.h>

#include "boot_watchdog.h"

#if DEBUG_SERIAL
namespace {

uint32_t lastDiagMs = 0;

void printDiagnostics(uint32_t nowMs, const NodeTelemetryRefs& refs) {
    Serial.printf("[Diag] up=%lu boots=%lu txok=%lu txdrop=%lu resyncs=%lu state=%d rssi=%d\n",
                  nowMs / 1000uL, nodeWatchdog().bootCount(), refs.txLink.sentOk(),
                  refs.txLink.sentDropped(), refs.txLink.radioResyncs(),
                  static_cast<int>(refs.arq.getState()), refs.arq.getLastRSSI());
    const sensors::RainMeterDebugInfo rainDbg = refs.rainMeter.getDebugInfo();
    Serial.printf("[Diag] anemo=%d vane=%d rain=%d aht=%d bmp=%d pmsState=%d\n",
                  refs.anemometer.ready() ? 1 : 0, refs.windVane.ready() ? 1 : 0,
                  refs.rainMeter.ready() ? 1 : 0, refs.aht.isOk() ? 1 : 0,
                  refs.bmpSensor.isOk() ? 1 : 0, static_cast<int>(refs.pms.state()));
    Serial.printf("[Diag] rain st=%u cal=%d jam=%d ang=%.1f span=%.1f L=%.1f R=%.1f rej=%lu\n",
                  static_cast<unsigned>(rainDbg.state), rainDbg.calibrated ? 1 : 0,
                  rainDbg.jammed ? 1 : 0, rainDbg.angleDeg, rainDbg.travelSpanDeg,
                  rainDbg.restLeftDeg, rainDbg.restRightDeg,
                  static_cast<unsigned long>(rainDbg.rejectedTips));
#if defined(ESP_PLATFORM) && defined(CONFIG_PM_PROFILING)
    esp_pm_dump_locks(stdout);
    fflush(stdout);
#endif
}

} // namespace

void pollDiagnostics(uint32_t nowMs, const NodeTelemetryRefs& refs) {
    if (nowMs - lastDiagMs >= 10000uL) {
        lastDiagMs = nowMs;
        printDiagnostics(nowMs, refs);
    }
}

uint32_t nextDiagnosticsDelayMs(uint32_t nowMs) {
    const uint32_t elapsedMs = nowMs - lastDiagMs;
    return (elapsedMs >= 10000uL) ? 0uL : (10000uL - elapsedMs);
}
#endif

#if CALIBRATION_MODE
namespace {

uint32_t lastCalibWindMs = 0;
uint32_t lastCalibEnvMs = 0;

} // namespace

void pollCalibrationTelemetry(uint32_t nowMs, const NodeTelemetryRefs& refs) {
    if (nowMs - lastCalibWindMs >= 1000uL) {
        lastCalibWindMs = nowMs;
        const sensors::RainMeterDebugInfo rainDbg = refs.rainMeter.getDebugInfo();
        Serial.printf("[CALIB] Vane raw=%.1f deg, cal=%.1f deg | Anemo RPM=%.1f, speed=%.2f m/s"
                      " | Rain=%.2f mm (st=%u cal=%d ang=%.1f span=%.1f L=%.1f R=%.1f rej=%lu)\n",
                      refs.windVane.getRawAngle(), refs.windVane.getAngle(),
                      refs.anemometer.getRPM(), refs.anemometer.getWindSpeed(), rainDbg.rainfall1h,
                      static_cast<unsigned>(rainDbg.state), rainDbg.calibrated ? 1 : 0,
                      rainDbg.angleDeg, rainDbg.travelSpanDeg, rainDbg.restLeftDeg,
                      rainDbg.restRightDeg, static_cast<unsigned long>(rainDbg.rejectedTips));
    }
    if (nowMs - lastCalibEnvMs >= 5000uL) {
        lastCalibEnvMs = nowMs;
        float temperatureC = 0.0f;
        float humidityPct = 0.0f;
        bool ahtOk = false;
        if (refs.aht.isOk()) {
            aht20::Aht20Reading ahtReading;
            ahtOk = refs.aht.read(ahtReading);
            temperatureC = ahtReading.temperatureC;
            humidityPct = ahtReading.humidityPct;
        }
        int32_t pressurePa = 0;
        bool bmpOk = refs.bmpSensor.isOk() && refs.bmpSensor.readPressurePa(pressurePa);
        const pms7003::PmsFrame& pmsFrame = refs.pms.latestFrame();
        Serial.printf("[CALIB] AHT ok=%d T=%.1f C RH=%.1f%% | BMP ok=%d P=%.1f hPa"
                      " | PMS state=%d PM1.0=%u PM2.5=%u PM10=%u\n",
                      ahtOk, temperatureC, humidityPct, bmpOk, pressurePa / 100.0f,
                      static_cast<int>(refs.pms.state()), pmsFrame.pm1_0_ae, pmsFrame.pm2_5_ae,
                      pmsFrame.pm10_0_ae);
    }
}
#endif
