#pragma once

#include <cstdint>

namespace sequencegap {

// Tracker counts dropped frames between consecutive 16-bit ARQ sequences.
class Tracker {
  public:
    // Observe returns the number of frames missed since the previous sequence.
    // A backward jump (peer restart or 16-bit wraparound) makes the old
    // baseline meaningless, so it resets and returns zero.
    uint32_t observe(uint16_t sequence);

  private:
    bool hasSequence_ = false;
    uint16_t lastSequence_ = 0;
};

} // namespace sequencegap
