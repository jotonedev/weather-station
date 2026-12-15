#ifndef BASE_WIFI_NTP_HTTP_H
#define BASE_WIFI_NTP_HTTP_H

#include <atomic>
#include <cstddef>
#include <cstdint>
#include <ctime>

class RtcOutbox;

// The clock counts as synced once it passes roughly 2020.
constexpr time_t kClockSyncedEpoch = 1600000000;

void delayWithHeartbeat(std::atomic<uint32_t>& heartbeatMs, uint32_t totalDelayMs);
void ensureWifi(std::atomic<uint32_t>& heartbeatMs);
bool syncClockOnce(std::atomic<uint32_t>& heartbeatMs, uint32_t timeoutMs);
int postToIngest(const char* url, const char* body, std::atomic<uint32_t>& heartbeatMs,
                 char* responseBuf = nullptr, size_t responseBufSize = 0);
void resetIngestClient();
bool startNtpSyncTask(RtcOutbox& outbox, std::atomic<bool>& clockSynced,
                      std::atomic<uint32_t>& ntpHeartbeatMs);

#endif // BASE_WIFI_NTP_HTTP_H
