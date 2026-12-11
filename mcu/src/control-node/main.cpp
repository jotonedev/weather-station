#include <Arduino.h>
#include <WiFi.h>
#include <Wire.h>
#include <esp_task_wdt.h>
#include <freertos/FreeRTOS.h>
#include <freertos/semphr.h>
#include <freertos/task.h>

#include <ARQ.h>
#include <Adafruit_AHTX0.h>
#include <Adafruit_BMP085.h>
#include <Anemometer.h>
#include <PMS.h>
#include <RadioAdapter.h>
#include <RainMeter.h>
#include <Sync.h>
#include <TxLink.h>
#include <Weather.h>
#include <WindVane.h>
#include <cc1101.h>

#include "SoftTwoWire.h"
#include "boot_watchdog.h"
#include "constants.h"
#include "debug_log.h"
#include "node_telemetry.h"
#include "sensor_sampler.h"

CC1101::Radio radio(RADIO_CS_PIN, SCK_PIN, MISO_PIN, MOSI_PIN, RADIO_GDO0_PIN);
CC1101RadioAdapter radioAdapter(radio);
ARQ::ARQ arq(radioAdapter, weather::kControlNodeAddr);
ARQ::TxLinkController txLink(arq, weather::kBaseStationAddr,
                             {TX_ACK_TIMEOUT_MS, TX_MAX_ATTEMPTS, 2, TX_BACKOFF_MS,
                              TX_HARD_TIMEOUT_MS, RADIO_REINIT_THRESHOLD});

Adafruit_AHTX0 aht;
Adafruit_BMP085 bmpSensor;
constexpr pms7003::PmsConfig kPmsConfig = {
    .sampleIntervalMs = PMS_SAMPLE_INTERVAL_MS,
    .warmupMs = PMS_WARMUP_MS,
    .readTimeoutMs = PMS_READ_TIMEOUT_MS,
    .reportExpiryMs = PMS_REPORT_EXPIRY_MS,
    .sleepRetryMs = PMS_SLEEP_RETRY_MS,
    .disconnectedRetryMs = PMS_DISCONNECTED_RETRY_MS,
};
Pms7003Driver pms(Serial2, kPmsConfig);

Anemometer anemometer(Wire, ANEMOMETER_SPEED_FACTOR, AS5600_DIAG_INTERVAL_MS);
RainMeter rainMeter(Wire1, RAIN_METER_CALIBRATION_MM_PER_TIP, AS5600_DIAG_INTERVAL_MS);
SoftTwoWire softWireWindVane(WIND_VANE_SDA_PIN, WIND_VANE_SCL_PIN);
WindVane windVane(softWireWindVane, WIND_VANE_CALIBRATION_OFFSET, AS5600_DIAG_INTERVAL_MS);

static SemaphoreHandle_t wireMutex = nullptr;
static TaskHandle_t mainLoopTaskHandle = nullptr;
#if !CALIBRATION_MODE
static bool pendingHasPms = false;
static uint32_t lastReadingMs = 0;
#endif

static bool isAnemometerStandstill(void* ctx) {
    return static_cast<const Anemometer*>(ctx)->isStandstill();
}

static void onAnemometerWake(void* ctx) {
    static_cast<WindVane*>(ctx)->notifyWake();
}

void IRAM_ATTR onRadioPacketIsr() {
    if (mainLoopTaskHandle != nullptr) {
        BaseType_t higherPriorityWoken = pdFALSE;
        vTaskNotifyGiveFromISR(mainLoopTaskHandle, &higherPriorityWoken);
        portYIELD_FROM_ISR(higherPriorityWoken);
    }
}

#if !CALIBRATION_MODE
static void reinitRadio() {
    arq.setPacketInterruptCallback(onRadioPacketIsr);
    ARQ::Status radioStatus = arq.initializeCC1101(weather::kArqPacketLength);
    txLink.noteRadioResync();
    if (radioStatus != ARQ::STATUS_OK) {
        DBG_PRINTF("[ERROR] Radio re-init failed, status %d\n", radioStatus);
        nodeWatchdog().storeLastError("radio_reinit");
    } else {
        DBG_PRINTLN("[OK] Radio re-initialized");
        arq.sleep();
    }
}
#endif

void setup() {
#if DEBUG_SERIAL || CALIBRATION_MODE
    Serial.begin(115200);
    delay(200);
#endif
    DBG_PRINTLN("\n==================================");
    DBG_PRINTLN("  Control Node Starting");
    DBG_PRINTLN("==================================");

    WiFi.mode(WIFI_OFF);
    btStop();
#ifdef RGB_BUILTIN
    rgbLedWrite(RGB_BUILTIN, 0, 0, 0);
#endif

    setupPowerManagement();
    nodeWatchdog().setupWatchdog();
    nodeWatchdog().loadBootCounter();

    wireMutex = xSemaphoreCreateMutex();
    if (wireMutex == nullptr) {
        DBG_PRINTLN("[ERROR] Failed to create wireMutex");
        nodeWatchdog().storeLastError("wire_mutex");
    }
    recoverI2cBusPins(SENSOR_I2C_SDA_PIN, SENSOR_I2C_SCL_PIN, true);
    Wire.begin(SENSOR_I2C_SDA_PIN, SENSOR_I2C_SCL_PIN, I2C_CLOCK_HZ);
    Wire.setTimeOut(I2C_TIMEOUT_MS);
    recoverI2cBusPins(RAIN_METER_SDA_PIN, RAIN_METER_SCL_PIN, true);
    Wire1.begin(RAIN_METER_SDA_PIN, RAIN_METER_SCL_PIN, I2C_CLOCK_HZ);
    Wire1.setTimeOut(I2C_TIMEOUT_MS);
    Serial2.begin(PMS_BAUD_RATE, SERIAL_8N1, PMS_RX_PIN, PMS_TX_PIN);
    softWireWindVane.beginSoftwareI2C();

    pms.begin(millis());
    aht.begin(&Wire, wireMutex);
    bmpSensor.begin(BMP085_ULTRAHIGHRES, &Wire, wireMutex);

    anemometer.setBusMutex(wireMutex);
    anemometer.setStandstillExitCallback(onAnemometerWake, &windVane);
    anemometer.initialize();
    windVane.setStandstillQuery(isAnemometerStandstill, &anemometer);
    windVane.initialize();
    rainMeter.initialize();

    const bool windVaneStarted =
        windVane.startTask(WIND_VANE_ACTIVE_PERIOD_MS, WIND_VANE_STANDSTILL_PERIOD_MS, 1, 0);
    const bool anemometerStarted =
        anemometer.startTask(ANEMOMETER_ACTIVE_PERIOD_MS, ANEMOMETER_STANDSTILL_PERIOD_MS, 2, 0);
    const bool rainMeterStarted =
        rainMeter.startTask(RAIN_METER_ACTIVE_PERIOD_MS, RAIN_METER_REST_PERIOD_MS, 1, 0);
    if (!windVaneStarted || !anemometerStarted || !rainMeterStarted) {
        DBG_PRINTLN("[ERROR] Sensor task start failed");
        nodeWatchdog().storeLastError("task_start");
    }

    mainLoopTaskHandle = xTaskGetCurrentTaskHandle();
    arq.setPacketInterruptCallback(onRadioPacketIsr);
    // Single-transmitter 433 MHz link; default CCA threshold trips on board/ambient noise.
    arq.enableCca(false);

    ARQ::Status radioStatus = arq.initializeCC1101(weather::kArqPacketLength);
    if (radioStatus != ARQ::STATUS_OK) {
        DBG_PRINTF("[ERROR] Radio init failed, status %d\n", radioStatus);
        nodeWatchdog().storeLastError("radio_init");
    } else {
        DBG_PRINTLN("[OK] Radio initialized");
        arq.sleep();
    }
}

void loop() {
    uint32_t nowMs = millis();

    if (tasksHealthy(anemometer.getLastHeartbeatMs(), windVane.getLastHeartbeatMs(),
                     rainMeter.getLastHeartbeatMs())) {
        esp_task_wdt_reset();
    }

    pms.poll(nowMs);

    const NodeTelemetryRefs telemetryRefs{
        anemometer, windVane, rainMeter, aht, bmpSensor, pms, arq, txLink,
    };

#if CALIBRATION_MODE
    pollCalibrationTelemetry(nowMs, telemetryRefs);
#else
    ARQ::TxLinkStepResult txResult = txLink.poll(nowMs);
    if (txResult.delivered) {
        if (pendingHasPms) {
            pms.markReportDelivered();
            pendingHasPms = false;
        }
        nodeWatchdog().markHealthyBoot();
    } else if (txResult.dropped) {
        pendingHasPms = false;
        DBG_PRINTF("[WARN] Reading dropped: %s\n",
                   txResult.dropReason != nullptr ? txResult.dropReason : "unknown");
        if (txResult.requestReinit || txResult.requestStallResync) {
            reinitRadio();
        }
    }

    if (nowMs - lastReadingMs >= REPORT_INTERVAL_MS) {
        lastReadingMs = nowMs;
        bool sampledHasPms = false;
        WeatherData reading =
            sampleAllSensors(nowMs, anemometer, windVane, rainMeter, aht, bmpSensor, pms, wireMutex,
                             arq, txLink, sampledHasPms);
        uint8_t wire[sizeof(WeatherData)];
        if (weather::packWeatherData(reading, wire, sizeof(wire)) &&
            txLink.submit(wire, sizeof(wire))) {
            pendingHasPms = sampledHasPms;
            DBG_PRINTLN("[INFO] Reading sampled");
        }
    }
#endif

    pollDiagnostics(nowMs, telemetryRefs);

#if !CALIBRATION_MODE
    if (txLink.phase() == ARQ::SendPhase::Transmitting) {
        ulTaskNotifyTake(pdTRUE, pdMS_TO_TICKS(50));
        return;
    }
    if (txLink.phase() == ARQ::SendPhase::Idle && !txLink.hasPending() &&
        pms.state() == pms7003::PmsState::Sleeping) {
        vTaskDelay(pdMS_TO_TICKS(500u));
        return;
    }
#endif
    vTaskDelay(pdMS_TO_TICKS(10u));
}
