#ifndef SEQUENCE_GAP_H
#define SEQUENCE_GAP_H

#include <cstdint>

namespace sequencegap {

// Tracker counts dropped frames between consecutive 16-bit ARQ sequences.
class Tracker {
  public:
    // Observe returns the number of frames missed since the previous sequence.
    // A backward jump (peer restart), a forward jump of at least half the
    // 16-bit range (wraparound), and the very first observation all reset the
    // baseline without counting frames.
    uint32_t observe(uint16_t sequence);

  private:
    bool hasSequence_ = false;
    uint16_t lastSequence_ = 0;
};

} // namespace sequencegap

#endif // SEQUENCE_GAP_H
