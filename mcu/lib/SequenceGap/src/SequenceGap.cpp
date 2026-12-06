#include "SequenceGap.h"

namespace sequencegap {

uint32_t Tracker::observe(uint16_t sequence) {
    uint32_t missed = 0;
    if (hasSequence_ && sequence > lastSequence_) {
        constexpr auto kResetThreshold = static_cast<uint16_t>(0x8000);
        auto const delta = static_cast<uint16_t>(sequence - lastSequence_);
        // A forward jump of at least half the range is a peer restart or a
        // wrap; the old baseline does not describe the link, so reset without
        // counting. Backward jumps reset too because sequence > lastSequence_
        // is false here.
        bool const reset = delta >= kResetThreshold;
        if (!reset && delta > 1) {
            missed = static_cast<uint32_t>(delta) - 1;
        }
    }
    lastSequence_ = sequence;
    hasSequence_ = true;
    return missed;
}

} // namespace sequencegap
