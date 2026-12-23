#ifndef AS5600_CONF_H
#define AS5600_CONF_H

#include <cstdint>

namespace as5600 {

// AS5600 CONF register values: HYST=LSB3 (0b11 << 2) paired with LPM1/LPM2/LPM3 power modes.
inline constexpr uint16_t kConfPmHystMask = 0x000Fu;
inline constexpr uint16_t kConfLpm1 = 0x000Du;
inline constexpr uint16_t kConfLpm2 = 0x000Eu;
inline constexpr uint16_t kConfLpm3 = 0x000Fu;

// Preserve upper CONF bits (including any factory settings) per datasheet Fig. 21 note 1.
inline constexpr uint16_t mergeConf(uint16_t current, uint16_t desired) {
    return static_cast<uint16_t>((current & ~kConfPmHystMask) | (desired & kConfPmHystMask));
}

// Default healthy magnet-diagnostics polling interval when not overridden by caller.
inline constexpr uint32_t kDefaultHealthyDiagIntervalMs = 180000uL;

} // namespace as5600

#endif // AS5600_CONF_H
