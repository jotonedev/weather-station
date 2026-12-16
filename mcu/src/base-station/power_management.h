#ifndef BASE_POWER_MANAGEMENT_H
#define BASE_POWER_MANAGEMENT_H

enum class RadioWakeupResult {
    Armed,
    PacketPending,
    StuckHigh,
    Fault,
};

void setupPowerManagement();
bool isPowerManagementOk();

class LightSleepGuard {
  public:
    LightSleepGuard();
    ~LightSleepGuard();

    LightSleepGuard(const LightSleepGuard&) = delete;
    LightSleepGuard& operator=(const LightSleepGuard&) = delete;

  private:
    bool held_ = false;
};

RadioWakeupResult armRadioGdo0Wakeup(bool radioReceiving, bool& prevGdo0High);
void waitForRadioWakeup(bool radioReceiving, bool& prevGdo0High);
bool isUsbSerialConnected();
void dumpPowerLocksIfUsbConnected();

#endif // BASE_POWER_MANAGEMENT_H
