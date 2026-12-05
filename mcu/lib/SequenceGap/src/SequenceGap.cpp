#include "SequenceGap.h"

namespace sequencegap {

uint32_t Tracker::observe(uint16_t sequence) {
    uint32_t missed = 0;
    if (hasSequence_) {
        uint16_t const delta = static_cast<uint16_t>(sequence - lastSequence_);
        // A backward jump is a peer restart or a 16-bit wrap; the old baseline
        // does not describe the link, so reset without counting.
        bool const reset = sequence < lastSequence_ || delta >= 0x8000;
        if (!reset && delta > 1) {
            missed = static_cast<uint32_t>(delta) - 1;
        }
    }
    lastSequence_ = sequence;
    hasSequence_ = true;
    return missed;
}

} // namespace sequencegap
