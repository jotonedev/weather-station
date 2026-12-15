#ifndef BASE_OUTBOX_SENDER_H
#define BASE_OUTBOX_SENDER_H

#include <atomic>
#include <cstdint>

class RtcOutbox;
class CountersNvs;

bool startOutboxSenderTask(RtcOutbox& outbox, CountersNvs& counters, const char* nodeId,
                           std::atomic<bool>& clockSynced, std::atomic<uint32_t>& framesMissed,
                           std::atomic<uint32_t>& senderHeartbeatMs);
void notifyOutboxSender();

#endif // BASE_OUTBOX_SENDER_H
