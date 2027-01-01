#include <Arduino.h>
#include <Wire.h>
#include <algorithm>
#include <driver/gpio.h>
#include <esp_system.h>
#include <esp_task_wdt.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>
#if !DEBUG_SERIAL && !CALIBRATION_MODE
#include <soc/soc.h>
#include <soc/usb_serial_jtag_reg.h>
#endif

#include <ARQ.h>
#include <AS5600.h>
#include <Adafruit_AHTX0.h>
#include <Adafruit_BMP085.h>
#include <Aht20Codec.h>
#include <Anemometer.h>
#include <PMS.h>
#include <RadioAdapter.h>
#include <RainMeter.h>
#include <TxLink.h>
#include <Weather.h>
#include <WindVane.h>
#include <cc1101.h>

#include "SoftTwoWire.h"
#include "boot_watchdog.h"
#include "constants.h"
#include "debug_log.h"
#include "node_telemetry.h"
#include "sensor_poller.h"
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
    .humidityStopPct = PMS_HUMIDITY_STOP_PCT,
    .humidityResumePct = PMS_HUMIDITY_RESUME_PCT,
    .humidityResumeReadings = PMS_HUMIDITY_RESUME_READINGS,
    .sampleFrames = PMS_SAMPLE_FRAMES,
};
Pms7003Driver pms(Serial2, kPmsConfig);

Anemometer anemometer(Wire, ANEMOMETER_SPEED_FACTOR, AS5600_DIAG_INTERVAL_MS);
RainMeter rainMeter(Wire1, RAIN_METER_CALIBRATION_MM_PER_TIP, AS5600_DIAG_INTERVAL_MS);
SoftTwoWire softWireWindVane(WIND_VANE_SDA_PIN, WIND_VANE_SCL_PIN);
WindVane windVane(softWireWindVane, WIND_VANE_CALIBRATION_OFFSET, AS5600_DIAG_INTERVAL_MS);
SoftTwoWire softWireEnv(ENV_I2C_SDA_PIN, ENV_I2C_SCL_PIN);
constexpr aht20::TemperatureJumpGuardConfig kAhtJumpGuardConfig = {
    .minValidTempC = AHT20_MIN_VALID_TEMP_C,
    .maxValidTempC = AHT20_MAX_VALID_TEMP_C,
    .maxJumpC = AHT20_MAX_TEMP_JUMP_C,
    .maxRateCPerMin = AHT20_MAX_TEMP_RATE_C_PER_MIN,
    .maxWindowMs = AHT20_JUMP_WINDOW_MS,
    .stepConfirmToleranceC = AHT20_STEP_CONFIRM_TOLERANCE_C,
};
aht20::TemperatureJumpGuard ahtTempGuard(kAhtJumpGuardConfig);

static TaskHandle_t mainLoopTaskHandle = nullptr;
#if !DEBUG_SERIAL && !CALIBRATION_MODE
static bool jtagPhyDisabled = false;
#endif
#if !CALIBRATION_MODE
static bool pendingHasPms = false;
static uint32_t lastReadingMs = 0;
#endif

static bool isAnemometerStandstill(void* ctx) {
    return static_cast<const Anemometer*>(ctx)->isStandstill();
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
    ARQ::Status radioStatus = arq.initializeCC1101(weather::kArqPacketLength, RADIO_TX_POWER_DBM);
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

    // Wi-Fi is never initialized (disabled via selective compilation); ensure BT is off.
    btStop();
#ifdef RGB_BUILTIN
    rgbLedWrite(RGB_BUILTIN, 0, 0, 0);
    // rgbLedWrite() leaves the RMT TX channel enabled, which permanently holds an
    // ESP_PM_CPU_FREQ_MAX lock and blocks automatic light sleep unless deinitialized.
    const uint8_t rgbPin =
        (RGB_BUILTIN >= SOC_GPIO_PIN_COUNT) ? (RGB_BUILTIN - SOC_GPIO_PIN_COUNT) : RGB_BUILTIN;
    rmtDeinit(rgbPin);
    pinMode(rgbPin, OUTPUT);
    digitalWrite(rgbPin, LOW);
    // Hold the WS2812 data pin low across automatic light-sleep GPIO isolation so it never
    // floats and clocks spurious green pulses into the LED.
    const auto rgbGpio = static_cast<gpio_num_t>(rgbPin);
    gpio_sleep_set_pull_mode(rgbGpio, GPIO_PULLDOWN_ONLY);
    gpio_hold_en(rgbGpio);
#endif

    nodeWatchdog().setupWatchdog();
    nodeWatchdog().loadBootCounter();
    setupPowerManagement();

    recoverI2cBusPins(ANEMOMETER_SDA_PIN, ANEMOMETER_SCL_PIN, true);
    Wire.begin(ANEMOMETER_SDA_PIN, ANEMOMETER_SCL_PIN, I2C_CLOCK_HZ);
    Wire.setTimeOut(I2C_TIMEOUT_MS);
    enableI2cSleepPullups(ANEMOMETER_SDA_PIN, ANEMOMETER_SCL_PIN);
    recoverI2cBusPins(RAIN_METER_SDA_PIN, RAIN_METER_SCL_PIN, true);
    Wire1.begin(RAIN_METER_SDA_PIN, RAIN_METER_SCL_PIN, I2C_CLOCK_HZ);
    Wire1.setTimeOut(I2C_TIMEOUT_MS);
    enableI2cSleepPullups(RAIN_METER_SDA_PIN, RAIN_METER_SCL_PIN);
    Serial2.begin(PMS_BAUD_RATE, SERIAL_8N1, PMS_RX_PIN, PMS_TX_PIN);
    softWireWindVane.beginSoftwareI2C();
    softWireEnv.beginSoftwareI2C();

    aht.begin(&softWireEnv);
    aht20::Aht20Reading initialAht;
    const bool initialAhtReadOk = aht.isOk() && aht.read(initialAht);
    const bool initialAhtOk =
        initialAhtReadOk && ahtTempGuard.accept(initialAht.temperatureC, millis());
    pms.updateHumidity(initialAhtOk ? initialAht.humidityPct : 0.0f, initialAhtOk);
#if CALIBRATION_MODE
    pms.begin(millis(), false);
#else
    // Defer initial PMS warmup after watchdog or crash-loop reboots to avoid draining the battery.
    const uint8_t resetReason = nodeWatchdog().lastResetReason();
    const bool wdtReset = (resetReason == static_cast<uint8_t>(ESP_RST_TASK_WDT)) ||
                          (resetReason == static_cast<uint8_t>(ESP_RST_INT_WDT)) ||
                          (resetReason == static_cast<uint8_t>(ESP_RST_WDT));
    const bool deferPmsWake = wdtReset || (nodeWatchdog().bootCount() >= 2uL);
    pms.begin(millis(), deferPmsWake);
#endif
    bmpSensor.begin(BMP085_ULTRAHIGHRES, &softWireEnv);

    anemometer.initialize();
    windVane.setStandstillQuery(isAnemometerStandstill, &anemometer);
    // Hardware DIR is tied to GND, and the vane sensor geometry reads CCW from above.
    windVane.initialize(AS5600_SW_DIRECTION_PIN, AS5600_COUNTERCLOCK_WISE);
    rainMeter.initialize();

    if (!startSensorPollerTask(anemometer, rainMeter, windVane)) {
        DBG_PRINTLN("[ERROR] Sensor poller task start failed");
        nodeWatchdog().storeLastError("task_start");
    }

    mainLoopTaskHandle = xTaskGetCurrentTaskHandle();
    arq.setPacketInterruptCallback(onRadioPacketIsr);
    // Single-transmitter 433 MHz link; default CCA threshold trips on board/ambient noise.
    arq.enableCca(false);

    ARQ::Status radioStatus = arq.initializeCC1101(weather::kArqPacketLength, RADIO_TX_POWER_DBM);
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

#if !DEBUG_SERIAL && !CALIBRATION_MODE
    // Keep native USB-Serial-JTAG active for a 5 s boot window so esptool auto-reset works,
    // then disable its PHY pads and pullups to save ~1.8 mA on solar/battery power.
    if (!jtagPhyDisabled && nowMs >= 5000uL) {
        CLEAR_PERI_REG_MASK(USB_SERIAL_JTAG_CONF0_REG, USB_SERIAL_JTAG_USB_PAD_ENABLE |
                                                           USB_SERIAL_JTAG_DP_PULLUP |
                                                           USB_SERIAL_JTAG_DM_PULLUP);
        jtagPhyDisabled = true;
    }
#endif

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
    if (txLink.hasPending()) {
        // Prevent automatic light sleep during synchronous radio.transmit() MARCSTATE poll.
        setLightSleepInhibited(true);
    }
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
            sampleAllSensors(nowMs, anemometer, windVane, rainMeter, aht, bmpSensor, softWireEnv,
                             ahtTempGuard, pms, arq, txLink, sampledHasPms);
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
    // Hold ESP_PM_NO_LIGHT_SLEEP while waiting on CC1101 GDO0 ACK interrupts or PMS7003 UART2
    // RX frames so automatic light sleep cannot drop UART bytes or miss edge-triggered GDO0.
    const bool inhibitLightSleep = (txLink.phase() == ARQ::SendPhase::Transmitting) ||
                                   (pms.state() == pms7003::PmsState::Reading);
    setLightSleepInhibited(inhibitLightSleep);

    if (txLink.phase() == ARQ::SendPhase::Transmitting) {
        ulTaskNotifyTake(pdTRUE, pdMS_TO_TICKS(50));
        return;
    }
    if (txLink.phase() == ARQ::SendPhase::Idle && !txLink.hasPending() &&
        (pms.state() == pms7003::PmsState::Sleeping ||
         pms.state() == pms7003::PmsState::WarmingUp)) {
        const uint32_t sleepNowMs = millis();
        const uint32_t elapsed = sleepNowMs - lastReadingMs;
        const uint32_t reportWaitMs =
            (elapsed >= REPORT_INTERVAL_MS) ? 0uL : (REPORT_INTERVAL_MS - elapsed);
        uint32_t waitMs = std::min(reportWaitMs, pms.nextEventDelayMs(sleepNowMs));
#if DEBUG_SERIAL
        waitMs = std::min(waitMs, nextDiagnosticsDelayMs(sleepNowMs));
#endif
        sleepWithWatchdog(waitMs);
        return;
    }
#else
    setLightSleepInhibited(pms.state() == pms7003::PmsState::Reading);
#endif
    vTaskDelay(pdMS_TO_TICKS(10u));
}
