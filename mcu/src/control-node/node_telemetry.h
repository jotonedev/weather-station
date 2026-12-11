#ifndef CONTROL_NODE_NODE_TELEMETRY_H
#define CONTROL_NODE_NODE_TELEMETRY_H

#include <cstdint>

#include "constants.h"

class Adafruit_AHTX0;
class Adafruit_BMP085;
class Anemometer;
class Pms7003Driver;
class RainMeter;
class WindVane;

namespace ARQ {
class ARQ;
class TxLinkController;
} // namespace ARQ

struct NodeTelemetryRefs {
    Anemometer& anemometer;
    WindVane& windVane;
    RainMeter& rainMeter;
    Adafruit_AHTX0& aht;
    Adafruit_BMP085& bmpSensor;
    const Pms7003Driver& pms;
    const ARQ::ARQ& arq;
    const ARQ::TxLinkController& txLink;
};

#if DEBUG_SERIAL
void pollDiagnostics(uint32_t nowMs, const NodeTelemetryRefs& refs);
uint32_t nextDiagnosticsDelayMs(uint32_t nowMs);
#else
inline void pollDiagnostics(uint32_t, const NodeTelemetryRefs&) {}
inline uint32_t nextDiagnosticsDelayMs(uint32_t) {
    return UINT32_MAX;
}
#endif

#if CALIBRATION_MODE
void pollCalibrationTelemetry(uint32_t nowMs, const NodeTelemetryRefs& refs);
#endif

#endif // CONTROL_NODE_NODE_TELEMETRY_H
