#include "sensor_poller.h"

#include <Arduino.h>
#include <MagnetDiagnostics.h>
#include <PollSchedule.h>
#include <algorithm>
#include <cstdint>
#include <esp_task_wdt.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>

#include "boot_watchdog.h"
#include "constants.h"
#include "debug_log.h"
#include "sensor_sampler.h"

namespace {

static_assert(ANEMOMETER_ACTIVE_PERIOD_MS > 0u && ANEMOMETER_STANDSTILL_PERIOD_MS > 0u &&
                  RAIN_METER_ACTIVE_PERIOD_MS > 0u && RAIN_METER_REST_PERIOD_MS > 0u &&
                  WIND_VANE_ACTIVE_PERIOD_MS > 0u && WIND_VANE_STANDSTILL_PERIOD_MS > 0u,
              "Sensor polling periods must be non-zero");
static_assert(SENSOR_POLLER_MAX_OVERDUE_MS > 0u &&
                  SENSOR_POLLER_MAX_OVERDUE_MS < WATCHDOG_TIMEOUT_MS,
              "Poller starvation bound must be within watchdog timeout");

struct SensorPollerContext {
    Anemometer* anemometer = nullptr;
    RainMeter* rainMeter = nullptr;
    WindVane* windVane = nullptr;
    SemaphoreHandle_t wireMutex = nullptr;
};

void recoverAnemoWireBus(void* ctx) {
    recoverWireBus(static_cast<SemaphoreHandle_t>(ctx));
}

void recoverRainWireBus(void* /*ctx*/) {
    recoverRainBus();
}

bool maybeRecoverBus(bool i2cError, poll_schedule::RecoveryGate& gate, uint32_t nowMs,
                     void (*recoverFn)(void*), void* ctx) {
    if (!gate.recordPoll(i2cError, nowMs, I2C_RECOVERY_FAIL_THRESHOLD, I2C_RECOVERY_COOLDOWN_MS)) {
        return false;
    }
    recoverFn(ctx);
    gate.lastRecoveryMs = millis();
    return true;
}

SensorPollerContext s_pollerCtx;
TaskHandle_t s_pollerTaskHandle = nullptr;

void sensorPollTask(void* arg) {
    auto* ctx = static_cast<SensorPollerContext*>(arg);
    if (ctx == nullptr || ctx->anemometer == nullptr || ctx->rainMeter == nullptr ||
        ctx->windVane == nullptr) {
        vTaskDelete(nullptr);
        return;
    }

    const esp_err_t wdtErr = esp_task_wdt_add(nullptr);
    const bool wdtRegistered = (wdtErr == ESP_OK);
    if (!wdtRegistered) {
        nodeWatchdog().storeLastError("poller_wdt");
        DBG_PRINTF("[WARN] SensorPollTask watchdog add failed: %d\n", wdtErr);
    }

    uint32_t nowMs = millis();
    uint32_t nextAnemoMs = nowMs;
    uint32_t nextRainMs = nowMs;
    uint32_t nextVaneMs = nowMs;
    bool wasStandstill = ctx->anemometer->isStandstill();
    poll_schedule::RecoveryGate wireRecovery;
    poll_schedule::RecoveryGate rainRecovery;

    while (true) {
        if (wdtRegistered) {
            esp_task_wdt_reset();
        }
        nowMs = millis();

        if (poll_schedule::isDue(nowMs, nextAnemoMs)) {
            const uint32_t anemoPeriodMs = ctx->anemometer->pollOnce(
                ANEMOMETER_ACTIVE_PERIOD_MS, ANEMOMETER_STANDSTILL_PERIOD_MS);
            // Refresh nowMs after polling so an I2C timeout (>= anemoPeriodMs) advances the
            // next deadline into the future instead of starving RainMeter and WindVane.
            nowMs = millis();
            const bool anemoI2cErr =
                (ctx->anemometer->getLastStatus() == sensors::MagnetDiagnostics::kStatusI2cError);
            if (maybeRecoverBus(anemoI2cErr, wireRecovery, nowMs, recoverAnemoWireBus,
                                ctx->wireMutex)) {
                nowMs = millis();
            }
            const bool standstill = ctx->anemometer->isStandstill();
            if (wasStandstill && !standstill) {
                nextVaneMs = nowMs;
            }
            wasStandstill = standstill;
            nextAnemoMs = poll_schedule::advanceDeadline(nextAnemoMs, anemoPeriodMs, nowMs);
        }

        const bool anemoStandstill = ctx->anemometer->isStandstill();

        // Refresh nowMs before lower-priority sensors; if anemometer is already due again
        // in active wind, loop back immediately unless this sensor is overdue past the
        // starvation bound so it can never miss its watchdog heartbeat.
        nowMs = millis();
        const bool rainOverdue =
            poll_schedule::isOverdueBy(nowMs, nextRainMs, SENSOR_POLLER_MAX_OVERDUE_MS);
        if (poll_schedule::isDue(nowMs, nextRainMs) &&
            (anemoStandstill || rainOverdue || !poll_schedule::isDue(nowMs, nextAnemoMs))) {
            const uint32_t rainPeriodMs =
                ctx->rainMeter->pollOnce(RAIN_METER_ACTIVE_PERIOD_MS, RAIN_METER_REST_PERIOD_MS);
            nowMs = millis();
            const bool rainI2cErr =
                (ctx->rainMeter->getLastStatus() == sensors::MagnetDiagnostics::kStatusI2cError);
            if (maybeRecoverBus(rainI2cErr, rainRecovery, nowMs, recoverRainWireBus, nullptr)) {
                nowMs = millis();
            }
            if (anemoStandstill && rainPeriodMs >= ANEMOMETER_STANDSTILL_PERIOD_MS) {
                nextRainMs = poll_schedule::alignToIdleGrid(nextAnemoMs, rainPeriodMs,
                                                            ANEMOMETER_STANDSTILL_PERIOD_MS);
            } else {
                nextRainMs = poll_schedule::advanceDeadline(nextRainMs, rainPeriodMs, nowMs);
            }
        }

        nowMs = millis();
        const bool vaneOverdue =
            poll_schedule::isOverdueBy(nowMs, nextVaneMs, SENSOR_POLLER_MAX_OVERDUE_MS);
        if (poll_schedule::isDue(nowMs, nextVaneMs) &&
            (anemoStandstill || vaneOverdue || !poll_schedule::isDue(nowMs, nextAnemoMs))) {
            const uint32_t vanePeriodMs =
                ctx->windVane->pollOnce(WIND_VANE_ACTIVE_PERIOD_MS, WIND_VANE_STANDSTILL_PERIOD_MS);
            nowMs = millis();
            if (anemoStandstill && vanePeriodMs >= ANEMOMETER_STANDSTILL_PERIOD_MS) {
                nextVaneMs = poll_schedule::alignToIdleGrid(nextAnemoMs, vanePeriodMs,
                                                            ANEMOMETER_STANDSTILL_PERIOD_MS);
            } else {
                nextVaneMs = poll_schedule::advanceDeadline(nextVaneMs, vanePeriodMs, nowMs);
            }
        }

        nowMs = millis();
        const uint32_t waitMs = std::min({
            poll_schedule::remainingMs(nowMs, nextAnemoMs),
            poll_schedule::remainingMs(nowMs, nextRainMs),
            poll_schedule::remainingMs(nowMs, nextVaneMs),
        });
        if (waitMs > 0u) {
            vTaskDelay(pdMS_TO_TICKS(waitMs));
        } else {
            // All periods are statically non-zero and advanceDeadline() strictly advances past
            // nowMs, so waitMs == 0 only occurs when another sensor became due during a poll.
            taskYIELD();
        }
    }
}

} // namespace

bool startSensorPollerTask(Anemometer& anemometer, RainMeter& rainMeter, WindVane& windVane,
                           SemaphoreHandle_t wireMutex) {
    if (s_pollerTaskHandle != nullptr) {
        return true;
    }
    s_pollerCtx.anemometer = &anemometer;
    s_pollerCtx.rainMeter = &rainMeter;
    s_pollerCtx.windVane = &windVane;
    s_pollerCtx.wireMutex = wireMutex;
    const BaseType_t res = xTaskCreatePinnedToCore(sensorPollTask, "SensorPollTask", 4096,
                                                   &s_pollerCtx, 2, &s_pollerTaskHandle, 0);
    return res == pdPASS;
}
