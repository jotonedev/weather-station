#ifndef BASE_STATUS_HEARTBEAT_H
#define BASE_STATUS_HEARTBEAT_H

#include <atomic>
#include <cstdint>

class CountersNvs;

// Heartbeat task posting base-station health counters to STATUS_URL. Uses only
// an already-connected WiFi link, so it never races the outbox sender's
// ensureWifi().
bool startStatusHeartbeatTask(CountersNvs& counters, const char* nodeId,
                              std::atomic<uint32_t>& framesMissed,
                              std::atomic<uint32_t>& statusHeartbeatMs);

#endif // BASE_STATUS_HEARTBEAT_H
