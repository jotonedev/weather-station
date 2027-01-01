#ifndef CONTROL_NODE_SENSOR_POLLER_H
#define CONTROL_NODE_SENSOR_POLLER_H

#include <Anemometer.h>
#include <RainMeter.h>
#include <WindVane.h>

bool startSensorPollerTask(Anemometer& anemometer, RainMeter& rainMeter, WindVane& windVane);

#endif // CONTROL_NODE_SENSOR_POLLER_H
