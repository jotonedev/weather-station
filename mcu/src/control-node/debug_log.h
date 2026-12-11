#ifndef CONTROL_NODE_DEBUG_LOG_H
#define CONTROL_NODE_DEBUG_LOG_H

#include <Arduino.h>

#include "constants.h"

#if DEBUG_SERIAL
#define DBG_PRINTLN(...) Serial.println(__VA_ARGS__)
#define DBG_PRINTF(...) Serial.printf(__VA_ARGS__)
#else
#define DBG_PRINTLN(...)                                                                           \
    do {                                                                                           \
        if (false) {                                                                               \
            Serial.println(__VA_ARGS__);                                                           \
        }                                                                                          \
    } while (0)
#define DBG_PRINTF(...)                                                                            \
    do {                                                                                           \
        if (false) {                                                                               \
            Serial.printf(__VA_ARGS__);                                                            \
        }                                                                                          \
    } while (0)
#endif

#endif // CONTROL_NODE_DEBUG_LOG_H
