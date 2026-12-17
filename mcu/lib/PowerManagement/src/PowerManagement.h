#ifndef POWER_MANAGEMENT_H
#define POWER_MANAGEMENT_H

#ifdef ARDUINO

#include <esp_pm.h>

namespace power_management {

using ErrorCallback = void (*)(const char* tag);

class PowerManagement {
  public:
    PowerManagement() = default;

    PowerManagement(const PowerManagement&) = delete;
    PowerManagement& operator=(const PowerManagement&) = delete;

    void setup(ErrorCallback onError = nullptr);
    bool isOk() const { return ok_; }
    void setLightSleepInhibited(bool inhibit);

    bool acquireNoLightSleepLock();
    void releaseNoLightSleepLock();

  private:
    bool ok_ = false;
    esp_pm_lock_handle_t noLightSleepLock_ = nullptr;
    bool noLightSleepHeld_ = false;
};

class LightSleepGuard {
  public:
    explicit LightSleepGuard(PowerManagement& pm);
    ~LightSleepGuard();

    LightSleepGuard(const LightSleepGuard&) = delete;
    LightSleepGuard& operator=(const LightSleepGuard&) = delete;

  private:
    PowerManagement& pm_;
    bool held_ = false;
};

} // namespace power_management

#endif // ARDUINO

#endif // POWER_MANAGEMENT_H
