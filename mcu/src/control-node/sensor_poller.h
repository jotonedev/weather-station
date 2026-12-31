#ifndef CONTROL_NODE_SENSOR_POLLER_H
#define CONTROL_NODE_SENSOR_POLLER_H

#include <Anemometer.h>
#include <RainMeter.h>
#include <WindVane.h>
#include <freertos/FreeRTOS.h>
#include <freertos/semphr.h>

bool startSensorPollerTask(Anemometer& anemometer, RainMeter& rainMeter, WindVane& windVane,
                           SemaphoreHandle_t wireMutex);

#endif // CONTROL_NODE_SENSOR_POLLER_H
