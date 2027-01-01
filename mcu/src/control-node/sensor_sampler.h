#ifndef CONTROL_NODE_SENSOR_SAMPLER_H
#define CONTROL_NODE_SENSOR_SAMPLER_H

#include <cstdint>

#include <ARQ.h>
#include <Adafruit_AHTX0.h>
#include <Adafruit_BMP085.h>
#include <Aht20Codec.h>
#include <Anemometer.h>
#include <PMS.h>
#include <RainMeter.h>
#include <TxLink.h>
#include <Weather.h>
#include <WindVane.h>

#include "SoftTwoWire.h"

void recoverWireBus();
void recoverRainBus();
void recoverEnvBus(SoftTwoWire& envBus);

WeatherData sampleAllSensors(uint32_t nowMs, Anemometer& anemometer, WindVane& windVane,
                             RainMeter& rainMeter, Adafruit_AHTX0& aht, Adafruit_BMP085& bmp180,
                             SoftTwoWire& envBus, aht20::TemperatureJumpGuard& tempGuard,
                             Pms7003Driver& pms, const ARQ::ARQ& arq,
                             const ARQ::TxLinkController& txLink, bool& sampledHasPms);

#endif // CONTROL_NODE_SENSOR_SAMPLER_H
