#include "power_management.h"

#include <Arduino.h>
#include <cstdio>
#include <driver/gpio.h>
#include <driver/usb_serial_jtag.h>
#include <esp_pm.h>
#include <esp_sleep.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>

#include "boot_watchdog.h"
#include "config.h"

namespace {

bool s_gpioWakeErrorRecorded = false;

power_management::PowerManagement& nodePowerManagement() {
    static power_management::PowerManagement s_powerManagement;
    return s_powerManagement;
}

} // namespace

void setupPowerManagement() {
    nodePowerManagement().setup([](const char* tag) { nodeWatchdog().storeLastError(tag); });
}

bool isPowerManagementOk() {
    return nodePowerManagement().isOk();
}

LightSleepGuard::LightSleepGuard() : guard_(nodePowerManagement()) {}

RadioWakeupResult armRadioGdo0Wakeup(bool radioReceiving, bool& prevGdo0High) {
    const auto gdo0Pin = static_cast<gpio_num_t>(RADIO_GDO0_PIN);
    if (!radioReceiving) {
        (void)gpio_wakeup_disable(gdo0Pin);
        prevGdo0High = false;
        return RadioWakeupResult::Fault;
    }

    if (digitalRead(RADIO_GDO0_PIN) == HIGH) {
        if (!prevGdo0High) {
            prevGdo0High = true;
            return RadioWakeupResult::PacketPending;
        }
        (void)gpio_intr_disable(gdo0Pin);
        (void)gpio_wakeup_disable(gdo0Pin);
        return RadioWakeupResult::StuckHigh;
    }

    prevGdo0High = false;
    const esp_err_t wakePinErr = gpio_wakeup_enable(gdo0Pin, GPIO_INTR_HIGH_LEVEL);
    const esp_err_t wakeSrcErr =
        (wakePinErr == ESP_OK) ? esp_sleep_enable_gpio_wakeup() : wakePinErr;
    if (wakeSrcErr != ESP_OK) {
        if (wakePinErr == ESP_OK) {
            (void)gpio_wakeup_disable(gdo0Pin);
        }
        if (!s_gpioWakeErrorRecorded) {
            s_gpioWakeErrorRecorded = true;
            nodeWatchdog().storeLastError("gpio_wake");
            Serial.printf("[ERROR] GDO0 wakeup enable failed: %d\n", wakeSrcErr);
        }
        (void)gpio_intr_enable(gdo0Pin);
        return RadioWakeupResult::Fault;
    }

    (void)gpio_intr_enable(gdo0Pin);
    if (digitalRead(RADIO_GDO0_PIN) == HIGH) {
        prevGdo0High = true;
        return RadioWakeupResult::PacketPending;
    }
    return RadioWakeupResult::Armed;
}

void waitForRadioWakeup(bool radioReceiving, bool& prevGdo0High) {
    switch (armRadioGdo0Wakeup(radioReceiving, prevGdo0High)) {
    case RadioWakeupResult::PacketPending:
        // Clear any queued ISR notify so the next idle cycle sleeps until a fresh edge.
        (void)ulTaskNotifyTake(pdTRUE, 0);
        break;
    case RadioWakeupResult::StuckHigh:
        // GDO0 stayed HIGH across consecutive polls; yield in bounded sleep to avoid starvation.
        vTaskDelay(pdMS_TO_TICKS(50));
        break;
    case RadioWakeupResult::Armed:
    case RadioWakeupResult::Fault:
        // Block on GDO0 packet interrupt, waking every 5000 ms for watchdog and fallback checks.
        (void)ulTaskNotifyTake(pdTRUE, pdMS_TO_TICKS(5000));
        break;
    }
}

bool isUsbSerialConnected() {
    return usb_serial_jtag_is_connected();
}

void dumpPowerLocksIfUsbConnected() {
#ifdef CONFIG_PM_PROFILING
    if (usb_serial_jtag_is_connected()) {
        Serial.flush();
        (void)esp_pm_dump_locks(stdout);
    }
#endif
}
