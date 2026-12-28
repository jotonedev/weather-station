#ifndef ARQ_H
#define ARQ_H

#include <array>
#include <atomic>
#include <cstddef>
#include <cstdint>

#ifdef ESP32
#include <esp_attr.h>
#define ARQ_IRAM_ATTR IRAM_ATTR
#else
#define ARQ_IRAM_ATTR
#endif

#include "RadioInterface.h"

namespace ARQ {

typedef std::uint8_t byte;
typedef std::uint8_t address_t;
typedef std::uint16_t length_t;
typedef std::uint16_t seq_t;
typedef std::uint8_t version_t;

constexpr length_t MAX_PAYLOAD_SIZE = 256;
constexpr version_t PROTOCOL_VERSION = 1;
constexpr uint8_t HEADER_SIZE = 7;
constexpr uint8_t ACK_PACKET_LENGTH = HEADER_SIZE + 1;
constexpr uint8_t MAX_RETRIES = 3;
constexpr size_t RX_FRAME_BUFFER_SIZE = 64;
// 2.4 kBaud GFSK (h ~= 4.30 at 5.2 kHz deviation inside the 58.04 kHz channel filter).
// Must stay >= 26000 / 448 = 58.036 kHz so CC1101::Radio::setRxBandwidth() accepts it.
// 64-bit preamble (26.7 ms) covers the 5 ms TX MARCSTATE poll plus RX autocal on ACK turnaround.
constexpr double DATA_RATE_KBAUD = 2.4;
constexpr double FREQUENCY_DEVIATION_KHZ = 5.2;
constexpr double RX_BANDWIDTH_KHZ = 58.1;
constexpr uint8_t PREAMBLE_BITS = 64;
// Private CC1101 sync word (DC-balanced per byte, max run 3, low preamble/self correlation).
constexpr uint16_t SYNC_WORD = 0xB447;

enum MessageType : byte {
    DATA_FRAME = 0xFF,
    ACK = 0x01,
    NACK = 0x04,
};

enum Status : byte {
    STATUS_OK = 0,
    STATUS_BUSY,
    STATUS_ERROR,
    STATUS_INVALID_PARAM,
    STATUS_CHIP_NOT_FOUND,
    STATUS_INVALID_SIZE,
    STATUS_TIMEOUT,
    STATUS_NACK_RECEIVED,
    STATUS_ACK_NOT_RECEIVED,
    STATUS_CHANNEL_BUSY,
};

enum class RadioState : uint8_t {
    IDLE,
    TRANSMITTING,
    WAITING_ACK,
    RECEIVING,
    SENDING_ACK,
    SLEEPING,
};

/**
 * @brief Represents a data link message for the ARQ protocol.
 */
struct __attribute__((packed)) Message {
    version_t version = PROTOCOL_VERSION;
    address_t source = 0;
    MessageType type = DATA_FRAME;
    seq_t sequence = 0;
    length_t length = 0;
    const byte* payload = nullptr;
};

/**
 * @brief Allows to send messages over the ARQ protocol
 */
class ARQ {
  public:
    using ClockFn = uint32_t (*)();

    explicit ARQ(RadioInterface& radio, address_t localAddress = 0, ClockFn clock = nullptr)
        : radio(radio), localAddress(localAddress), clockFn(clock) {}
    ~ARQ();

    ARQ(const ARQ&) = delete;
    ARQ& operator=(const ARQ&) = delete;

    Status initializeCC1101(uint8_t packetLength = 48, int8_t txPowerDbm = 7);

    void setLocalAddress(address_t addr) { localAddress = addr; }
    address_t getLocalAddress() const { return localAddress; }

    Status startSendData(const byte* data, length_t length, address_t target);
    Status startReceiveData(address_t localAddress);
    Status startReceiveData();
    Status enterRxMode();

    // Main unified polling loop called inside void loop()
    Status poll(uint32_t ackTimeoutMs = 1000);
    Status sleep();
    void resetToIdle();
    using InterruptCallback = void (*)();
    void setPacketInterruptCallback(InterruptCallback cb) {
        packetInterruptCallback.store(cb, std::memory_order_release);
    }

    // Internal received message access
    bool available() const { return hasNewMessage; }
    Status readMessage(Message& outMessage, byte* outPayloadBuffer = nullptr, length_t maxLen = 0);

    // Signal quality and link metrics
    int8_t getLastRSSI() const { return lastRssi; }
    uint8_t getLastLQI() const { return lastLqi; }

    // Transmission statistics
    uint32_t getTxSuccessCount() const { return txSuccessCount; }
    uint32_t getTxTimeoutCount() const { return txTimeoutCount; }
    uint32_t getTxRetryCount() const { return totalRetries; }
    uint32_t getRxDuplicateCount() const { return rxDuplicateCount; }
    uint32_t getLastRTT() const { return lastRTT; }

    RadioState getState() const { return currentState.load(std::memory_order_acquire); }
    uint8_t getRadioMarcstate() { return radio.getMarcstate(); }

    // Clear Channel Assessment (CCA / LBT)
    void enableCca(bool enable) { ccaEnabled = enable; }
    bool isCcaEnabled() const { return ccaEnabled; }
    bool isChannelClear() { return radio.isChannelClear(); }
    bool isCarrierDetected() { return radio.isCarrierDetected(); }

  protected:
    RadioInterface& radio;
    uint8_t packetLength = 59;
    address_t localAddress = 0;
    bool ccaEnabled = true;
    std::atomic<RadioState> currentState{RadioState::IDLE};
    std::atomic<bool> packetDone{false};
    uint32_t opStartTime = 0;

    // Performance & signal metrics
    int8_t lastRssi = 0;
    uint8_t lastLqi = 0;
    uint32_t txStartTime = 0;
    uint32_t lastRTT = 0;
    uint32_t txSuccessCount = 0;
    uint32_t txTimeoutCount = 0;
    uint32_t totalRetries = 0;
    uint32_t rxDuplicateCount = 0;

    // TX state
    uint8_t retryCount = 0;
    address_t currentTarget = 0;
    MessageType currentTxType = DATA_FRAME;
    seq_t currentTxSeq = 0;
    std::array<uint8_t, RX_FRAME_BUFFER_SIZE> txBuffer{};

    // Internal RX message storage
    bool hasNewMessage = false;
    Message rxMessage;
    std::array<uint8_t, RX_FRAME_BUFFER_SIZE> rxPayloadBuffer{};
    bool hasLastReceived = false;
    address_t lastReceivedSource = 0;
    seq_t lastReceivedSeq = 0;

    Status sendACK(address_t target, seq_t sequence);
    Status sendMessage(Message& message, address_t target);

    // State handlers for poll()
    static Status handleStateTransmitting();
    Status handleStateWaitingAck(uint32_t ackTimeoutMs);
    static Status handleStateSendingAck();
    Status handleStateReceiving();

    static std::atomic<ARQ*> instance;
    static void isrHandler();
    void handleInterrupt();
    uint32_t currentMillis() const;
    std::atomic<InterruptCallback> packetInterruptCallback{nullptr};
    ClockFn clockFn = nullptr;
};

} // namespace ARQ

#endif // ARQ_H
