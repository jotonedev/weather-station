#ifdef ARDUINO

#include "As5600Device.h"

As5600Device::As5600Device(TwoWire& wire, uint16_t expectedConf, bool useRawAngle,
                           uint32_t healthyDiagIntervalMs)
    : as5600_(&wire), expectedConf_(expectedConf), useRawAngle_(useRawAngle),
      healthyDiagIntervalMs_((healthyDiagIntervalMs > 0uL)
                                 ? healthyDiagIntervalMs
                                 : as5600::kDefaultHealthyDiagIntervalMs) {}

As5600Device::~As5600Device() {
    if (ownsMutex_ && busMutex_ != nullptr) {
        vSemaphoreDelete(busMutex_);
        busMutex_ = nullptr;
        ownsMutex_ = false;
    }
}

void As5600Device::setBusMutex(SemaphoreHandle_t mutex) {
    if (ownsMutex_ && busMutex_ != nullptr) {
        vSemaphoreDelete(busMutex_);
        ownsMutex_ = false;
    }
    busMutex_ = mutex;
}

bool As5600Device::setExpectedConf(uint16_t conf) {
    int err = AS5600_ERROR_I2C_WRITE_0;
    bool verified = false;
    {
        MutexGuard busLock(busMutex_);
        if (!busLock.locked()) {
            CriticalSection lock(spinlock_);
            lastErrorCode_ = err;
            return false;
        }
        if (conf == expectedConf_ && configVerified_) {
            return true;
        }
        expectedConf_ = conf;
        verified = configureSensor(err);
        configVerified_ = verified;
        if (!verified) {
            needsDiag_ = true;
        }
    }
    CriticalSection lock(spinlock_);
    lastErrorCode_ = err;
    return verified;
}

bool As5600Device::configureSensor(int& errOut) {
    const uint16_t current = as5600_.getConfiguration();
    errOut = as5600_.lastError();
    if (errOut != AS5600_OK) {
        return false;
    }
    const uint16_t target = as5600::mergeConf(current, expectedConf_);
    as5600_.setConfiguration(target);
    errOut = as5600_.lastError();
    if (errOut != AS5600_OK) {
        return false;
    }
    const uint16_t actual = as5600_.getConfiguration();
    errOut = as5600_.lastError();
    return errOut == AS5600_OK &&
           (actual & as5600::kConfPmHystMask) == (expectedConf_ & as5600::kConfPmHystMask);
}

int As5600Device::initialize(uint8_t directionPin, uint8_t direction) {
    if (busMutex_ == nullptr) {
        busMutex_ = xSemaphoreCreateMutex();
        ownsMutex_ = (busMutex_ != nullptr);
    }

    int err = AS5600_ERROR_I2C_READ_0;
    {
        MutexGuard busLock(busMutex_);
        if (busLock.locked()) {
            as5600_.begin(directionPin);
            as5600_.setDirection(direction);
            configVerified_ = configureSensor(err);
            needsDiag_ = true;
            hasLastDiag_ = false;
            lastDiagMs_ = 0;
            lastMagnetHealthy_ = false;
        }
    }

    CriticalSection lock(spinlock_);
    lastErrorCode_ = err;
    return err;
}

As5600Reading As5600Device::poll() {
    As5600Reading reading;
    int err = AS5600_ERROR_I2C_READ_0;
    {
        MutexGuard busLock(busMutex_);
        if (!busLock.locked()) {
            reading.nowMs = millis();
            reading.nowUs = micros();
            reading.i2cOk = false;
            reading.err = err;
            CriticalSection lock(spinlock_);
            lastErrorCode_ = err;
            return reading;
        }
        const uint32_t nowMs = millis();
        reading.nowMs = nowMs;
        reading.nowUs = micros();
        reading.rawAngle = useRawAngle_ ? as5600_.rawAngle() : as5600_.readAngle();
        err = as5600_.lastError();
        reading.i2cOk = (err == AS5600_OK);

        if (!reading.i2cOk) {
            needsDiag_ = true;
        } else {
            const uint32_t diagIntervalMs = lastMagnetHealthy_ ? healthyDiagIntervalMs_ : 1000uL;
            const bool shouldDiag = needsDiag_ || !configVerified_ || !hasLastDiag_ ||
                                    (nowMs - lastDiagMs_ >= diagIntervalMs);
            if (shouldDiag) {
                const uint16_t conf = as5600_.getConfiguration();
                err = as5600_.lastError();
                if (err != AS5600_OK) {
                    reading.i2cOk = false;
                    needsDiag_ = true;
                } else if (!configVerified_ || (conf & as5600::kConfPmHystMask) !=
                                                   (expectedConf_ & as5600::kConfPmHystMask)) {
                    configVerified_ = configureSensor(err);
                    if (!configVerified_) {
                        reading.i2cOk = false;
                        needsDiag_ = true;
                    }
                }

                uint8_t status = 0;
                uint8_t agc = 0;
                uint16_t mag = 0;
                if (reading.i2cOk) {
                    status = as5600_.readStatus();
                    err = as5600_.lastError();
                    if (err != AS5600_OK) {
                        reading.i2cOk = false;
                        needsDiag_ = true;
                    }
                }
                if (reading.i2cOk) {
                    agc = as5600_.readAGC();
                    err = as5600_.lastError();
                    if (err != AS5600_OK) {
                        reading.i2cOk = false;
                        needsDiag_ = true;
                    }
                }
                if (reading.i2cOk) {
                    mag = as5600_.readMagnitude();
                    err = as5600_.lastError();
                    if (err != AS5600_OK) {
                        reading.i2cOk = false;
                        needsDiag_ = true;
                    }
                }
                if (reading.i2cOk) {
                    const bool validStatus = sensors::MagnetDiagnostics::isValidStatus(status);
                    reading.hasDiag = true;
                    reading.diagStatus = status;
                    reading.diagAgc = agc;
                    reading.diagMagnitude = mag;
                    needsDiag_ = !validStatus;
                    hasLastDiag_ = true;
                    lastDiagMs_ = nowMs;
                    lastMagnetHealthy_ = sensors::MagnetDiagnostics::isHealthyStatus(status);
                }
            }
        }
    }

    reading.err = err;
    CriticalSection lock(spinlock_);
    lastErrorCode_ = err;
    return reading;
}

bool As5600Device::probeReady() {
    uint8_t status = 0;
    int err = AS5600_ERROR_I2C_READ_0;
    bool locked = false;
    {
        MutexGuard busLock(busMutex_);
        locked = busLock.locked();
        if (locked) {
            status = as5600_.readStatus();
            err = as5600_.lastError();
        }
    }
    {
        CriticalSection lock(spinlock_);
        lastErrorCode_ = err;
    }
    return locked && err == AS5600_OK && sensors::MagnetDiagnostics::isHealthyStatus(status);
}

bool As5600Device::isConnected() {
    bool ok = false;
    int err = AS5600_ERROR_I2C_READ_0;
    {
        MutexGuard busLock(busMutex_);
        if (busLock.locked()) {
            ok = as5600_.isConnected();
            err = as5600_.lastError();
        }
    }
    CriticalSection lock(spinlock_);
    lastErrorCode_ = err;
    return ok;
}

bool As5600Device::magnetDetected() {
    bool ok = false;
    int err = AS5600_ERROR_I2C_READ_0;
    {
        MutexGuard busLock(busMutex_);
        if (busLock.locked()) {
            ok = as5600_.magnetDetected();
            err = as5600_.lastError();
        }
    }
    CriticalSection lock(spinlock_);
    lastErrorCode_ = err;
    return ok;
}

bool As5600Device::magnetTooStrong() {
    bool ok = false;
    int err = AS5600_ERROR_I2C_READ_0;
    {
        MutexGuard busLock(busMutex_);
        if (busLock.locked()) {
            ok = as5600_.magnetTooStrong();
            err = as5600_.lastError();
        }
    }
    CriticalSection lock(spinlock_);
    lastErrorCode_ = err;
    return ok;
}

bool As5600Device::magnetTooWeak() {
    bool ok = false;
    int err = AS5600_ERROR_I2C_READ_0;
    {
        MutexGuard busLock(busMutex_);
        if (busLock.locked()) {
            ok = as5600_.magnetTooWeak();
            err = as5600_.lastError();
        }
    }
    CriticalSection lock(spinlock_);
    lastErrorCode_ = err;
    return ok;
}

int As5600Device::lastError() const {
    CriticalSection lock(spinlock_);
    return lastErrorCode_;
}

#endif // ARDUINO
