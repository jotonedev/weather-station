#include <chrono>
#include <cstring>

#ifdef ARDUINO
#include <Arduino.h>
#endif

#include "ARQ.h"

namespace ARQ {

constexpr uint8_t kRxFrameBufferSize = static_cast<uint8_t>(RX_FRAME_BUFFER_SIZE);
constexpr uint8_t kMinPacketLength = HEADER_SIZE + 1;
constexpr uint8_t kMaxPacketLength = kRxFrameBufferSize + 1;

// milliseconds since an arbitrary fixed epoch. Uses the Arduino timer on the
// device and the host steady clock in host unit tests.
uint32_t nowMillis() {
#ifdef ARDUINO
    return millis();
#else
    using namespace std::chrono;
    return static_cast<uint32_t>(
        duration_cast<milliseconds>(steady_clock::now().time_since_epoch()).count());
#endif
}

std::atomic<ARQ*> ARQ::instance{nullptr};

uint32_t ARQ::currentMillis() const {
    return (clockFn != nullptr) ? clockFn() : nowMillis();
}

ARQ::~ARQ() {
    // std::atomic<ARQ*>::compare_exchange_strong requires a non-const ARQ*& argument.
    ARQ* expected = this; // NOLINT(misc-const-correctness)
    instance.compare_exchange_strong(expected, nullptr, std::memory_order_acq_rel);
}

Status ARQ::initializeCC1101(uint8_t packetLength, int8_t txPowerDbm) {
    if (packetLength < kMinPacketLength || packetLength > kMaxPacketLength) {
        return STATUS_INVALID_PARAM;
    }

    instance.store(this, std::memory_order_release);
    this->packetLength = packetLength - 1; // Subtract 1 for the address byte in the packet
    this->hasNewMessage = false;
    this->hasLastReceived = false;
    this->retryCount = 0;
    this->packetDone.store(false, std::memory_order_release);
    this->currentState.store(RadioState::IDLE, std::memory_order_release);

    txBuffer.fill(0);
    rxPayloadBuffer.fill(0);

    auto status = radio.begin();
    if (status != RadioStatus::Ok) {
        return STATUS_CHIP_NOT_FOUND;
    }

    radio.setModulation(Modulation::Gfsk);
    status = radio.setFrequency(433.5);
    if (status != RadioStatus::Ok) {
        return STATUS_INVALID_PARAM;
    }
    status = radio.setFrequencyDeviation(FREQUENCY_DEVIATION_KHZ);
    if (status != RadioStatus::Ok) {
        return STATUS_INVALID_PARAM;
    }

    status = radio.setRxBandwidth(RX_BANDWIDTH_KHZ);
    if (status != RadioStatus::Ok) {
        return STATUS_INVALID_PARAM;
    }
    status = radio.setDataRate(DATA_RATE_KBAUD);
    if (status != RadioStatus::Ok) {
        return STATUS_INVALID_PARAM;
    }
    radio.setOutputPower(txPowerDbm);

    radio.setPacketLengthMode(PacketLengthMode::Fixed, packetLength);
    radio.setPacketFormat(PacketFormat::Normal);
    radio.setAddressFilteringMode(AddressFilteringMode::CheckBroadcast0255);

    status = radio.setPreambleLength(PREAMBLE_BITS);
    if (status != RadioStatus::Ok) {
        return STATUS_INVALID_PARAM;
    }
    radio.setSyncWord(SYNC_WORD);
    radio.setSyncMode(SyncMode::Bits1516);

    radio.setCrc(true);
    radio.setDataWhitening(true);
    status = radio.setManchester(false);
    if (status != RadioStatus::Ok) {
        return STATUS_INVALID_PARAM;
    }
    status = radio.setFec(true);
    if (status != RadioStatus::Ok) {
        return STATUS_INVALID_PARAM;
    }

    radio.setCcaMode(CcaMode::RssiAndNotRx);

    radio.setReceiveAction(isrHandler, GdoPin::Gdo0);

    currentState.store(RadioState::IDLE, std::memory_order_release);

    return STATUS_OK;
}

Status ARQ::startSendData(const byte* data, length_t length, address_t target) {
    if (data == nullptr && length > 0) {
        return STATUS_INVALID_PARAM;
    }
    if (HEADER_SIZE + length > this->packetLength) {
        return STATUS_INVALID_SIZE;
    }

    if (currentState.load(std::memory_order_acquire) == RadioState::SLEEPING) {
        radio.wakeUp();
        currentState.store(RadioState::IDLE, std::memory_order_release);
    }

    // If currently listening, gracefully put radio to idle first
    if (currentState.load(std::memory_order_acquire) == RadioState::RECEIVING) {
        radio.idle();
        currentState.store(RadioState::IDLE, std::memory_order_release);
    }

    if (currentState.load(std::memory_order_acquire) != RadioState::IDLE) {
        return STATUS_BUSY;
    }

    currentTxSeq++;
    txStartTime = currentMillis();
    Message message{
        .version = PROTOCOL_VERSION,
        .source = this->localAddress,
        .type = DATA_FRAME,
        .sequence = currentTxSeq,
        .length = length,
        .payload = data,
    };
    return this->sendMessage(message, target);
}

Status ARQ::enterRxMode() {
    packetDone.store(false, std::memory_order_release);
    auto const status = radio.startReceive(this->localAddress);
    if (status != RadioStatus::Ok) {
        return STATUS_ERROR;
    }
    return STATUS_OK;
}

Status ARQ::startReceiveData(address_t localAddress) {
    const RadioState state = currentState.load(std::memory_order_acquire);
    if (state != RadioState::IDLE && state != RadioState::SLEEPING) {
        return STATUS_BUSY;
    }
    this->localAddress = localAddress;
    return startReceiveData();
}

Status ARQ::startReceiveData() {
    if (currentState.load(std::memory_order_acquire) == RadioState::SLEEPING) {
        radio.wakeUp();
        currentState.store(RadioState::IDLE, std::memory_order_release);
    }
    if (currentState.load(std::memory_order_acquire) != RadioState::IDLE) {
        return STATUS_BUSY;
    }

    packetDone.store(false, std::memory_order_release);
    opStartTime = currentMillis();

    radio.setReceiveAction(isrHandler, GdoPin::Gdo0);
    auto const status = enterRxMode();
    if (status != STATUS_OK) {
        return STATUS_ERROR;
    }

    currentState.store(RadioState::RECEIVING, std::memory_order_release);
    return STATUS_OK;
}

Status ARQ::sleep() {
    const RadioState state = currentState.load(std::memory_order_acquire);
    if (state == RadioState::SLEEPING) {
        return STATUS_OK;
    }
    if (state != RadioState::IDLE && state != RadioState::RECEIVING) {
        return STATUS_BUSY;
    }

    radio.sleep();
    currentState.store(RadioState::SLEEPING, std::memory_order_release);
    return STATUS_OK;
}

void ARQ::resetToIdle() {
    auto const fullPacketLength = static_cast<uint8_t>(this->packetLength + 1);
    radio.idle();
    radio.setPacketLengthMode(PacketLengthMode::Fixed, fullPacketLength);
    packetDone.store(false, std::memory_order_release);
    retryCount = 0;
    currentState.store(RadioState::IDLE, std::memory_order_release);
}

Status ARQ::poll(uint32_t ackTimeoutMs) {
    switch (currentState.load(std::memory_order_acquire)) {
    case RadioState::IDLE:
    case RadioState::SLEEPING:
        return STATUS_OK;
    case RadioState::WAITING_ACK:
        return handleStateWaitingAck(ackTimeoutMs);
    case RadioState::RECEIVING:
        return handleStateReceiving();
    default:
        return STATUS_OK;
    }
}

Status ARQ::handleStateTransmitting() {
    return STATUS_OK;
}

Status ARQ::handleStateWaitingAck(uint32_t ackTimeoutMs) {
    auto const fullPacketLength = static_cast<uint8_t>(this->packetLength + 1);
    if (packetDone.exchange(false, std::memory_order_acq_rel) || radio.hasRxPacket()) {
        uint8_t buffer[kRxFrameBufferSize];
        size_t bytesRead = 0;

        auto const status = radio.readData(buffer, HEADER_SIZE, &bytesRead);
        if (status == RadioStatus::Ok && bytesRead >= HEADER_SIZE) {
            version_t const ver = buffer[0];
            address_t const src = buffer[1];
            auto const type = static_cast<MessageType>(buffer[2]);
            seq_t const seq = static_cast<seq_t>(buffer[3]) | (static_cast<seq_t>(buffer[4]) << 8);

            if (ver == PROTOCOL_VERSION && type == ACK && src == currentTarget &&
                seq == currentTxSeq) {
                lastRssi = radio.getRssi();
                lastLqi = radio.getLqi();
                lastRTT = currentMillis() - txStartTime;
                txSuccessCount++;
                radio.setPacketLengthMode(PacketLengthMode::Fixed, fullPacketLength);
                radio.idle();
                currentState.store(RadioState::IDLE, std::memory_order_release);
                return STATUS_OK;
            }
        }

        // Not our ACK or packet corrupt; keep listening in RX mode
        if (enterRxMode() != STATUS_OK) {
            radio.setPacketLengthMode(PacketLengthMode::Fixed, fullPacketLength);
            radio.idle();
            currentState.store(RadioState::IDLE, std::memory_order_release);
            return STATUS_ERROR;
        }
    }

    // Check if timeout for this attempt expired
    if (currentMillis() - opStartTime >= ackTimeoutMs) {
        retryCount++;
        if (retryCount < MAX_RETRIES) {
            totalRetries++;
            // Restore full fixed frame length before retransmitting saved txBuffer
            radio.setPacketLengthMode(PacketLengthMode::Fixed, fullPacketLength);
            RadioStatus status;
            if (ccaEnabled) {
                status =
                    radio.transmitWithCca(txBuffer.data(), this->packetLength, currentTarget, 3);
            } else {
                status = radio.transmit(txBuffer.data(), this->packetLength, currentTarget);
            }
            if (status != RadioStatus::Ok && status != RadioStatus::ChannelBusy) {
                radio.idle();
                currentState.store(RadioState::IDLE, std::memory_order_release);
                return STATUS_ERROR;
            }
            packetDone.store(false, std::memory_order_release);
            opStartTime = currentMillis();
            radio.setPacketLengthMode(PacketLengthMode::Fixed, ACK_PACKET_LENGTH);
            if (enterRxMode() != STATUS_OK) {
                radio.setPacketLengthMode(PacketLengthMode::Fixed, fullPacketLength);
                radio.idle();
                currentState.store(RadioState::IDLE, std::memory_order_release);
                return STATUS_ERROR;
            }
            currentState.store(RadioState::WAITING_ACK, std::memory_order_release);
            return STATUS_BUSY;
        }
        // All 3 attempts exhausted
        txTimeoutCount++;
        radio.setPacketLengthMode(PacketLengthMode::Fixed, fullPacketLength);
        radio.idle();
        currentState.store(RadioState::IDLE, std::memory_order_release);
        return STATUS_TIMEOUT;
    }

    return STATUS_BUSY;
}

Status ARQ::handleStateSendingAck() {
    return STATUS_OK;
}

Status ARQ::handleStateReceiving() {
    if (!packetDone.exchange(false, std::memory_order_acq_rel) && !radio.hasRxPacket()) {
        return STATUS_BUSY;
    }

    uint8_t buffer[kRxFrameBufferSize];
    size_t bytesRead = 0;

    auto const status = radio.readData(buffer, this->packetLength, &bytesRead);
    if (status != RadioStatus::Ok || bytesRead < HEADER_SIZE) {
        if (enterRxMode() != STATUS_OK) {
            radio.idle();
            currentState.store(RadioState::IDLE, std::memory_order_release);
        }
        return STATUS_ERROR;
    }

    lastRssi = radio.getRssi();
    lastLqi = radio.getLqi();

    version_t const ver = buffer[0];
    address_t const src = buffer[1];
    auto const type = static_cast<MessageType>(buffer[2]);
    seq_t const seq = static_cast<seq_t>(buffer[3]) | (static_cast<seq_t>(buffer[4]) << 8);
    length_t const len = static_cast<length_t>(buffer[5]) | (static_cast<length_t>(buffer[6]) << 8);

    if (ver != PROTOCOL_VERSION) {
        if (enterRxMode() != STATUS_OK) {
            radio.idle();
            currentState.store(RadioState::IDLE, std::memory_order_release);
        }
        return STATUS_ERROR;
    }

    if (type == DATA_FRAME) {
        if (len > (this->packetLength - HEADER_SIZE)) {
            if (enterRxMode() != STATUS_OK) {
                radio.idle();
                currentState.store(RadioState::IDLE, std::memory_order_release);
            }
            return STATUS_INVALID_SIZE;
        }

        // Check for duplicate packet
        bool const isDuplicate =
            (hasLastReceived && lastReceivedSource == src && lastReceivedSeq == seq);
        if (isDuplicate) {
            rxDuplicateCount++;
        } else {
            rxMessage.version = ver;
            rxMessage.source = src;
            rxMessage.type = type;
            rxMessage.sequence = seq;
            rxMessage.length = len;
            if (len > 0) {
                memcpy(rxPayloadBuffer.data(), buffer + HEADER_SIZE, len);
            }
            rxMessage.payload = rxPayloadBuffer.data();
            hasNewMessage = true;

            lastReceivedSource = src;
            lastReceivedSeq = seq;
            hasLastReceived = true;
        }

        // Reply with ACK to the sender
        return sendACK(src, seq);
    }

    // Other packet types: ignore and keep receiving
    if (enterRxMode() != STATUS_OK) {
        radio.idle();
        currentState.store(RadioState::IDLE, std::memory_order_release);
        return STATUS_ERROR;
    }
    return STATUS_BUSY;
}

Status ARQ::readMessage(Message& outMessage, byte* outPayloadBuffer, length_t maxLen) {
    if (!hasNewMessage) {
        return STATUS_BUSY;
    }

    outMessage = rxMessage;
    if (outPayloadBuffer != nullptr && maxLen >= rxMessage.length) {
        if (rxMessage.length > 0) {
            memcpy(outPayloadBuffer, rxPayloadBuffer.data(), rxMessage.length);
        }
        outMessage.payload = outPayloadBuffer;
    } else {
        outMessage.payload = rxPayloadBuffer.data();
    }

    hasNewMessage = false;
    return STATUS_OK;
}

Status ARQ::sendACK(address_t target, seq_t sequence) {
    Message ackMessage{
        .version = PROTOCOL_VERSION,
        .source = this->localAddress,
        .type = ACK,
        .sequence = sequence,
        .length = 0,
        .payload = nullptr,
    };
    return this->sendMessage(ackMessage, target);
}

Status ARQ::sendMessage(Message& message, address_t target) {
    if (HEADER_SIZE + message.length > this->packetLength) {
        return STATUS_INVALID_SIZE;
    }

    const RadioState state = currentState.load(std::memory_order_acquire);
    if (state != RadioState::IDLE && state != RadioState::RECEIVING) {
        return STATUS_BUSY;
    }

    packetDone.store(false, std::memory_order_release);
    opStartTime = currentMillis();
    currentTxType = message.type;
    currentTarget = target;

    txBuffer[0] = message.version;
    txBuffer[1] = message.source;
    txBuffer[2] = static_cast<uint8_t>(message.type);
    txBuffer[3] = static_cast<uint8_t>(message.sequence & 0xFF);
    txBuffer[4] = static_cast<uint8_t>((message.sequence >> 8) & 0xFF);
    txBuffer[5] = static_cast<uint8_t>(message.length & 0xFF);
    txBuffer[6] = static_cast<uint8_t>((message.length >> 8) & 0xFF);

    if (message.length > 0 && message.payload != nullptr) {
        memcpy(txBuffer.data() + HEADER_SIZE, message.payload, message.length);
    }
    if (this->packetLength > HEADER_SIZE + message.length) {
        memset(txBuffer.data() + HEADER_SIZE + message.length, 0,
               this->packetLength - (HEADER_SIZE + message.length));
    }

    if (message.type == DATA_FRAME) {
        retryCount = 0;
    }

    bool const isControlFrame = (message.type == ACK || message.type == NACK);
    auto const fullPacketLength = static_cast<uint8_t>(this->packetLength + 1);
    uint8_t const txPayloadLen = isControlFrame ? HEADER_SIZE : this->packetLength;

    if (isControlFrame) {
        radio.setPacketLengthMode(PacketLengthMode::Fixed, ACK_PACKET_LENGTH);
    }

    RadioStatus status;
    if (ccaEnabled && message.type == DATA_FRAME) {
        status = radio.transmitWithCca(txBuffer.data(), txPayloadLen, target, 5);
    } else {
        status = radio.transmit(txBuffer.data(), txPayloadLen, target);
    }

    if (status != RadioStatus::Ok) {
        if (isControlFrame) {
            radio.setPacketLengthMode(PacketLengthMode::Fixed, fullPacketLength);
        }
        if (status == RadioStatus::ChannelBusy) {
            radio.idle();
            currentState.store(RadioState::IDLE, std::memory_order_release);
            return STATUS_CHANNEL_BUSY;
        }
        radio.idle();
        currentState.store(RadioState::IDLE, std::memory_order_release);
        return STATUS_ERROR;
    }

    if (isControlFrame) {
        radio.setPacketLengthMode(PacketLengthMode::Fixed, fullPacketLength);
        packetDone.store(false, std::memory_order_release);
        if (enterRxMode() != STATUS_OK) {
            radio.idle();
            currentState.store(RadioState::IDLE, std::memory_order_release);
            return STATUS_ERROR;
        }
        currentState.store(RadioState::RECEIVING, std::memory_order_release);
        return STATUS_OK;
    }
    packetDone.store(false, std::memory_order_release);
    opStartTime = currentMillis();
    radio.setPacketLengthMode(PacketLengthMode::Fixed, ACK_PACKET_LENGTH);
    auto const rxStatus = enterRxMode();
    if (rxStatus != STATUS_OK) {
        radio.setPacketLengthMode(PacketLengthMode::Fixed, fullPacketLength);
        radio.idle();
        currentState.store(RadioState::IDLE, std::memory_order_release);
        return STATUS_ERROR;
    }
    currentState.store(RadioState::WAITING_ACK, std::memory_order_release);
    return STATUS_OK;
}

void ARQ_IRAM_ATTR ARQ::isrHandler() {
    ARQ* active = instance.load(std::memory_order_acquire);
    if (active != nullptr) {
        active->handleInterrupt();
    }
}

void ARQ_IRAM_ATTR ARQ::handleInterrupt() {
    packetDone.store(true, std::memory_order_release);
    InterruptCallback cb = packetInterruptCallback.load(std::memory_order_acquire);
    if (cb != nullptr) {
        cb();
    }
}

} // namespace ARQ
