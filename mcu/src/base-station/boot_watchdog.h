#ifndef BASE_BOOT_WATCHDOG_H
#define BASE_BOOT_WATCHDOG_H

#include <BootWatchdog.h>
#include <cstdint>

namespace ARQ {
class ARQ;
} // namespace ARQ

class CountersNvs;
class RtcOutbox;

boot_watchdog::BootWatchdog& nodeWatchdog();
bool tasksHealthy(uint32_t senderHb, uint32_t ntpHb);
void logBaseDiagnostics(uint32_t nowMs, CountersNvs& counters, RtcOutbox& outbox, ARQ::ARQ& arq,
                        uint32_t missedFrames);

#endif // BASE_BOOT_WATCHDOG_H
