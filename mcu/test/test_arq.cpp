#include <gmock/gmock.h>
#include <gtest/gtest.h>

#include <cstddef>
#include <cstdint>
#include <cstring>
#include <deque>
#include <vector>

#include "ARQ.h"
#include "TxLink.h"

using ::testing::_; // NOLINT(bugprone-reserved-identifier)/gtest matcher convention
using ::testing::Invoke;
using ::testing::NiceMock;
using ::testing::Return;

namespace {

class MockRadio : public ARQ::RadioInterface {
  public:
    MOCK_METHOD(ARQ::RadioStatus, begin, (), (override));
    MOCK_METHOD(void, setModulation, (ARQ::Modulation), (override));
    MOCK_METHOD(ARQ::RadioStatus, setFrequency, (double), (override));
    MOCK_METHOD(ARQ::RadioStatus, setFrequencyDeviation, (double), (override));
    MOCK_METHOD(ARQ::RadioStatus, setRxBandwidth, (double), (override));
    MOCK_METHOD(ARQ::RadioStatus, setDataRate, (double), (override));
    MOCK_METHOD(void, setOutputPower, (int8_t), (override));
    MOCK_METHOD(void, setPacketLengthMode, (ARQ::PacketLengthMode, uint8_t), (override));
    MOCK_METHOD(void, setPacketFormat, (ARQ::PacketFormat), (override));
    MOCK_METHOD(void, setAddressFilteringMode, (ARQ::AddressFilteringMode), (override));
    MOCK_METHOD(ARQ::RadioStatus, setPreambleLength, (uint8_t), (override));
    MOCK_METHOD(void, setSyncWord, (uint16_t), (override));
    MOCK_METHOD(void, setSyncMode, (ARQ::SyncMode), (override));
    MOCK_METHOD(void, setCrc, (bool), (override));
    MOCK_METHOD(void, setDataWhitening, (bool), (override));
    MOCK_METHOD(ARQ::RadioStatus, setManchester, (bool), (override));
    MOCK_METHOD(ARQ::RadioStatus, setFec, (bool), (override));
    MOCK_METHOD(void, setCcaMode, (ARQ::CcaMode), (override));
    MOCK_METHOD(void, setReceiveAction, (void (*)(), ARQ::GdoPin), (override));
    MOCK_METHOD(bool, hasRxPacket, (), (override));
    MOCK_METHOD(ARQ::RadioStatus, readData, (uint8_t*, size_t, size_t*), (override));
    MOCK_METHOD(ARQ::RadioStatus, startReceive, (uint8_t), (override));
    MOCK_METHOD(ARQ::RadioStatus, transmit, (uint8_t*, size_t, uint8_t), (override));
    MOCK_METHOD(ARQ::RadioStatus, transmitWithCca, (uint8_t*, size_t, uint8_t, uint8_t),
                (override));
    MOCK_METHOD(void, idle, (), (override));
    MOCK_METHOD(void, sleep, (), (override));
    MOCK_METHOD(void, wakeUp, (), (override));
    MOCK_METHOD(int8_t, getRssi, (), (override));
    MOCK_METHOD(uint8_t, getLqi, (), (override));
    MOCK_METHOD(bool, isChannelClear, (), (override));
    MOCK_METHOD(bool, isCarrierDetected, (), (override));
    MOCK_METHOD(uint8_t, getMarcstate, (), (override));
};

// Stateful CC1101 fake enforcing hardware MARCSTATE, FIFO, address filter, and GDO0 rules.
class FakeRadio : public ARQ::RadioInterface {
  public:
    static constexpr uint8_t kMarcSleep = 0x00;
    static constexpr uint8_t kMarcIdle = 0x01;
    static constexpr uint8_t kMarcRx = 0x0D;
    static constexpr uint8_t kMarcRxFifoOverflow = 0x11;
    static constexpr uint8_t kMarcTx = 0x13;
    static constexpr size_t kFifoCapacityBytes = 64;

    struct FrameRecord {
        uint8_t addr = 0;
        std::vector<uint8_t> payload;
        int8_t rssi = -55;
        uint8_t lqi = 32;
        bool crcOk = true;
    };

    ARQ::RadioStatus begin() override {
        initialized_ = true;
        marcstate_ = kMarcIdle;
        rxFifo_.clear();
        rxFifoBytes_ = 0;
        iocfg0_ = 0x00;
        receiveAction_ = nullptr;
        return ARQ::RadioStatus::Ok;
    }

    void setModulation(ARQ::Modulation mod) override { (void)mod; }

    ARQ::RadioStatus setFrequency(double megahertz) override {
        const bool inBand = (megahertz >= 300.0 && megahertz <= 348.0) ||
                            (megahertz >= 387.0 && megahertz <= 464.0) ||
                            (megahertz >= 779.0 && megahertz <= 928.0);
        if (!inBand) {
            return ARQ::RadioStatus::InvalidParam;
        }
        return ARQ::RadioStatus::Ok;
    }

    ARQ::RadioStatus setFrequencyDeviation(double kilohertz) override {
        if (kilohertz <= 0.0 || kilohertz > 381.0) {
            return ARQ::RadioStatus::InvalidParam;
        }
        return ARQ::RadioStatus::Ok;
    }

    ARQ::RadioStatus setRxBandwidth(double kilohertz) override {
        if (kilohertz < 58.0 || kilohertz > 812.0) {
            return ARQ::RadioStatus::InvalidParam;
        }
        return ARQ::RadioStatus::Ok;
    }

    ARQ::RadioStatus setDataRate(double kilobaud) override {
        if (kilobaud < 0.6 || kilobaud > 500.0) {
            return ARQ::RadioStatus::InvalidParam;
        }
        return ARQ::RadioStatus::Ok;
    }

    void setOutputPower(int8_t decibelMilliwatt) override { (void)decibelMilliwatt; }

    void setPacketLengthMode(ARQ::PacketLengthMode mode, uint8_t length) override {
        pktLenMode_ = mode;
        pktLen_ = length;
    }

    void setPacketFormat(ARQ::PacketFormat format) override { (void)format; }

    void setAddressFilteringMode(ARQ::AddressFilteringMode mode) override {
        addrFilterMode_ = mode;
    }

    ARQ::RadioStatus setPreambleLength(uint8_t bits) override {
        switch (bits) {
        case 16:
        case 24:
        case 32:
        case 48:
        case 64:
        case 96:
        case 128:
        case 192:
            preambleBits_ = bits;
            return ARQ::RadioStatus::Ok;
        default:
            return ARQ::RadioStatus::InvalidParam;
        }
    }

    void setSyncWord(uint16_t word) override { (void)word; }
    void setSyncMode(ARQ::SyncMode mode) override { (void)mode; }
    void setCrc(bool enabled) override { (void)enabled; }
    void setDataWhitening(bool enabled) override { (void)enabled; }

    ARQ::RadioStatus setManchester(bool enabled) override {
        (void)enabled;
        return ARQ::RadioStatus::Ok;
    }

    ARQ::RadioStatus setFec(bool enabled) override {
        (void)enabled;
        return ARQ::RadioStatus::Ok;
    }

    void setCcaMode(ARQ::CcaMode mode) override { (void)mode; }

    void setReceiveAction(void (*handler)(), ARQ::GdoPin pin) override {
        if (pin == ARQ::GdoPin::Gdo0) {
            receiveAction_ = handler;
            iocfg0_ = 0x01;
        }
    }

    bool hasRxPacket() override {
        return initialized_ && marcstate_ != kMarcSleep &&
               (marcstate_ == kMarcRxFifoOverflow || !rxFifo_.empty());
    }

    ARQ::RadioStatus readData(uint8_t* data, size_t length, size_t* read) override {
        if (read != nullptr) {
            *read = 0;
        }
        if (!initialized_ || marcstate_ == kMarcSleep) {
            return ARQ::RadioStatus::Error;
        }
        if (marcstate_ == kMarcRxFifoOverflow) {
            flushRx();
            marcstate_ = kMarcIdle;
            return ARQ::RadioStatus::Error;
        }
        if (rxFifo_.empty() || data == nullptr || pktLen_ == 0 ||
            length < static_cast<size_t>(pktLen_) - 1) {
            flushRx();
            marcstate_ = kMarcIdle;
            return ARQ::RadioStatus::Error;
        }

        const FrameRecord frame = rxFifo_.front();
        flushRx();
        lastRssi_ = frame.rssi;
        lastLqi_ = frame.lqi;
        marcstate_ = kMarcIdle;

        if (!frame.crcOk) {
            return ARQ::RadioStatus::Error;
        }

        std::memcpy(data, frame.payload.data(), frame.payload.size());
        if (read != nullptr) {
            *read = frame.payload.size();
        }
        return ARQ::RadioStatus::Ok;
    }

    ARQ::RadioStatus startReceive(uint8_t address) override {
        if (!initialized_ || marcstate_ == kMarcSleep) {
            return ARQ::RadioStatus::Error;
        }
        if (failNextStartReceiveCount_ > 0) {
            failNextStartReceiveCount_--;
            marcstate_ = kMarcIdle;
            return ARQ::RadioStatus::Error;
        }
        flushRx();
        localAddr_ = address;
        iocfg0_ = 0x01;
        marcstate_ = kMarcRx;
        return ARQ::RadioStatus::Ok;
    }

    ARQ::RadioStatus transmit(uint8_t* data, size_t length, uint8_t address) override {
        if (!initialized_ || marcstate_ == kMarcSleep || data == nullptr || pktLen_ == 0 ||
            length != static_cast<size_t>(pktLen_) - 1) {
            return ARQ::RadioStatus::Error;
        }

        marcstate_ = kMarcTx;
        const std::vector<uint8_t> payload(data, data + length);
        txHistory_.push_back(FrameRecord{
            .addr = address,
            .payload = payload,
            .rssi = airRssi_,
            .lqi = airLqi_,
            .crcOk = true,
        });
        marcstate_ = kMarcIdle;

        if (dropNextTxCount_ > 0) {
            dropNextTxCount_--;
            return ARQ::RadioStatus::Ok;
        }

        bool crcOk = true;
        if (corruptNextTxCrcCount_ > 0) {
            corruptNextTxCrcCount_--;
            crcOk = false;
        }

        if (peer_ != nullptr) {
            peer_->injectRxFrame(address, payload.data(), payload.size(), airRssi_, airLqi_, crcOk);
        }
        return ARQ::RadioStatus::Ok;
    }

    ARQ::RadioStatus transmitWithCca(uint8_t* data, size_t length, uint8_t address,
                                     uint8_t maxAttempts) override {
        (void)maxAttempts;
        if (!initialized_ || marcstate_ == kMarcSleep || data == nullptr || pktLen_ == 0 ||
            length != static_cast<size_t>(pktLen_) - 1) {
            return ARQ::RadioStatus::Error;
        }
        if (ccaBusy_) {
            marcstate_ = kMarcRx;
            return ARQ::RadioStatus::ChannelBusy;
        }
        return transmit(data, length, address);
    }

    void idle() override {
        if (initialized_ && marcstate_ != kMarcSleep) {
            marcstate_ = kMarcIdle;
        }
    }

    void sleep() override {
        if (!initialized_) {
            return;
        }
        flushRx();
        marcstate_ = kMarcSleep;
    }

    void wakeUp() override {
        if (initialized_ && marcstate_ == kMarcSleep) {
            marcstate_ = kMarcIdle;
        }
    }

    int8_t getRssi() override { return lastRssi_; }
    uint8_t getLqi() override { return lastLqi_; }
    bool isChannelClear() override { return !ccaBusy_; }
    bool isCarrierDetected() override { return ccaBusy_; }
    uint8_t getMarcstate() override { return marcstate_; }

    // Test driver helpers
    void setIsrEnabled(bool enabled) { isrEnabled_ = enabled; }
    void setCcaBusy(bool busy) { ccaBusy_ = busy; }
    void setAirQuality(int8_t rssi, uint8_t lqi) {
        airRssi_ = rssi;
        airLqi_ = lqi;
    }
    void connect(FakeRadio* peer) { peer_ = peer; }
    void dropNextTx(size_t count = 1) { dropNextTxCount_ = count; }
    void corruptNextTxCrc(size_t count = 1) { corruptNextTxCrcCount_ = count; }
    void failNextStartReceive(size_t count = 1) { failNextStartReceiveCount_ = count; }

    void injectRxFifoOverflow() {
        if (initialized_ && marcstate_ != kMarcSleep) {
            marcstate_ = kMarcRxFifoOverflow;
        }
    }

    void injectRxFrame(uint8_t addr, const uint8_t* payload, size_t len, int8_t rssi = -55,
                       uint8_t lqi = 32, bool crcOk = true) {
        if (!initialized_ || marcstate_ != kMarcRx) {
            return;
        }
        if (addrFilterMode_ == ARQ::AddressFilteringMode::CheckBroadcast0255 &&
            addr != localAddr_ && addr != 0 && addr != 255) {
            return;
        }
        if (pktLenMode_ != ARQ::PacketLengthMode::Fixed || pktLen_ == 0 || payload == nullptr ||
            len != static_cast<size_t>(pktLen_) - 1) {
            return;
        }

        const size_t frameFifoBytes = static_cast<size_t>(pktLen_) + 2;
        if (rxFifoBytes_ + frameFifoBytes > kFifoCapacityBytes) {
            marcstate_ = kMarcRxFifoOverflow;
            return;
        }

        rxFifo_.push_back(FrameRecord{
            .addr = addr,
            .payload = std::vector<uint8_t>(payload, payload + len),
            .rssi = rssi,
            .lqi = lqi,
            .crcOk = crcOk,
        });
        rxFifoBytes_ += frameFifoBytes;
        marcstate_ = kMarcIdle; // Models MCSM1.RXOFF_MODE = IDLE

        if (isrEnabled_ && receiveAction_ != nullptr && iocfg0_ == 0x01) {
            receiveAction_();
        }
    }

    [[nodiscard]] bool isInitialized() const { return initialized_; }
    [[nodiscard]] uint8_t preambleBits() const { return preambleBits_; }
    [[nodiscard]] uint8_t iocfg0() const { return iocfg0_; }
    [[nodiscard]] uint8_t localAddress() const { return localAddr_; }
    [[nodiscard]] size_t txCount() const { return txHistory_.size(); }
    [[nodiscard]] size_t rxFifoCount() const { return rxFifo_.size(); }
    [[nodiscard]] uint8_t packetLength() const { return pktLen_; }
    [[nodiscard]] const std::vector<FrameRecord>& txHistory() const { return txHistory_; }

  private:
    void flushRx() {
        rxFifo_.clear();
        rxFifoBytes_ = 0;
    }

    bool initialized_ = false;
    uint8_t marcstate_ = kMarcIdle;
    uint8_t iocfg0_ = 0x00;
    uint8_t localAddr_ = 0;

    ARQ::PacketLengthMode pktLenMode_ = ARQ::PacketLengthMode::Fixed;
    uint8_t pktLen_ = 0;
    ARQ::AddressFilteringMode addrFilterMode_ = ARQ::AddressFilteringMode::CheckBroadcast0255;
    uint8_t preambleBits_ = 0;

    void (*receiveAction_)() = nullptr;
    bool isrEnabled_ = true;
    bool ccaBusy_ = false;
    int8_t airRssi_ = -55;
    uint8_t airLqi_ = 32;
    int8_t lastRssi_ = 0;
    uint8_t lastLqi_ = 0;

    std::deque<FrameRecord> rxFifo_;
    size_t rxFifoBytes_ = 0;
    std::vector<FrameRecord> txHistory_;

    FakeRadio* peer_ = nullptr;
    size_t dropNextTxCount_ = 0;
    size_t corruptNextTxCrcCount_ = 0;
    size_t failNextStartReceiveCount_ = 0;
};

// Fill a frame header and sequential 1-based payload bytes into the caller buffer.
void fillFrame(uint8_t* data, size_t* read, ARQ::address_t src, ARQ::MessageType type,
               ARQ::seq_t seq, ARQ::length_t payloadLen) {
    data[0] = ARQ::PROTOCOL_VERSION;
    data[1] = src;
    data[2] = static_cast<uint8_t>(type);
    data[3] = static_cast<uint8_t>(seq & 0xFF);
    data[4] = static_cast<uint8_t>((seq >> 8) & 0xFF);
    data[5] = static_cast<uint8_t>(payloadLen & 0xFF);
    data[6] = static_cast<uint8_t>((payloadLen >> 8) & 0xFF);
    for (ARQ::length_t i = 0; i < payloadLen; ++i) {
        data[ARQ::HEADER_SIZE + i] = static_cast<uint8_t>(i + 1);
    }
    *read = static_cast<size_t>(ARQ::HEADER_SIZE) + payloadLen;
}

// Fill a header plus 4-byte payload into the caller buffer, as a received frame.
void fillDataFrame(uint8_t* data, size_t length, size_t* read, ARQ::seq_t seq) {
    (void)length;
    fillFrame(data, read, 1, ARQ::DATA_FRAME, seq, 4);
}

} // namespace

TEST(Arq, InitializesRadioConfiguration) {
    NiceMock<MockRadio> mock;
    EXPECT_CALL(mock, begin()).WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(mock, setFrequency(433.5)).WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(mock, setFrequencyDeviation(ARQ::FREQUENCY_DEVIATION_KHZ))
        .WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(mock, setRxBandwidth(ARQ::RX_BANDWIDTH_KHZ)).WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(mock, setDataRate(ARQ::DATA_RATE_KBAUD)).WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(mock, setPacketLengthMode(ARQ::PacketLengthMode::Fixed, 48));
    EXPECT_CALL(mock, setPreambleLength(ARQ::PREAMBLE_BITS)).WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(mock, setSyncWord(ARQ::SYNC_WORD));
    EXPECT_CALL(mock, setReceiveAction(_, ARQ::GdoPin::Gdo0));

    ARQ::ARQ arq(mock, 1);
    EXPECT_EQ(arq.initializeCC1101(), ARQ::STATUS_OK);
    EXPECT_EQ(arq.getState(), ARQ::RadioState::IDLE);
}

TEST(Arq, InitializeRejectsMissingChip) {
    NiceMock<MockRadio> mock;
    EXPECT_CALL(mock, begin()).WillOnce(Return(ARQ::RadioStatus::Error));

    ARQ::ARQ arq(mock, 1);
    EXPECT_EQ(arq.initializeCC1101(), ARQ::STATUS_CHIP_NOT_FOUND);
}

TEST(Arq, ReinitializeReattachesReceiveActionAfterBegin) {
    NiceMock<MockRadio> mock;
    ARQ::ARQ arq(mock, 2);
    ASSERT_EQ(arq.initializeCC1101(), ARQ::STATUS_OK);

    const ::testing::InSequence seq;
    EXPECT_CALL(mock, begin()).WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(mock, setPreambleLength(ARQ::PREAMBLE_BITS)).WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(mock, setReceiveAction(_, ARQ::GdoPin::Gdo0)).Times(1);

    EXPECT_EQ(arq.initializeCC1101(), ARQ::STATUS_OK);
    EXPECT_EQ(arq.getState(), ARQ::RadioState::IDLE);
}

TEST(Arq, SendHappyPathWithAck) {
    NiceMock<MockRadio> mock;
    ARQ::ARQ arq(mock, 1);
    ASSERT_EQ(arq.initializeCC1101(), ARQ::STATUS_OK);

    EXPECT_CALL(mock, transmitWithCca(_, _, 2, 5)).WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(mock, startReceive(1)).WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(mock, hasRxPacket()).WillOnce(Return(true));
    EXPECT_CALL(mock, readData(_, _, _))
        .WillOnce(Invoke([](uint8_t* data, size_t length, size_t* read) {
            (void)length;
            data[0] = ARQ::PROTOCOL_VERSION;
            data[1] = 2; // source is the base station
            data[2] = ARQ::ACK;
            data[3] = 1; // first sequence number
            data[4] = 0;
            data[5] = 0;
            data[6] = 0;
            *read = 7;
            return ARQ::RadioStatus::Ok;
        }));
    EXPECT_CALL(mock, idle()).Times(1);

    uint8_t payload[4] = {1, 2, 3, 4};
    EXPECT_EQ(arq.startSendData(payload, 4, 2), ARQ::STATUS_OK);
    EXPECT_EQ(arq.poll(1000), ARQ::STATUS_OK);
    EXPECT_EQ(arq.getState(), ARQ::RadioState::IDLE);
    EXPECT_EQ(arq.getTxSuccessCount(), 1);
}

TEST(Arq, SendReportsChannelBusy) {
    NiceMock<MockRadio> mock;
    ARQ::ARQ arq(mock, 1);
    ASSERT_EQ(arq.initializeCC1101(), ARQ::STATUS_OK);

    EXPECT_CALL(mock, transmitWithCca(_, _, _, _)).WillOnce(Return(ARQ::RadioStatus::ChannelBusy));
    EXPECT_CALL(mock, startReceive(_)).Times(0);
    EXPECT_CALL(mock, idle()).Times(1);

    uint8_t payload[4] = {1, 2, 3, 4};
    EXPECT_EQ(arq.startSendData(payload, 4, 2), ARQ::STATUS_CHANNEL_BUSY);
    EXPECT_EQ(arq.getState(), ARQ::RadioState::IDLE);
}

TEST(Arq, SendRejectsOversizePayload) {
    NiceMock<MockRadio> mock;
    EXPECT_CALL(mock, transmitWithCca(_, _, _, _)).Times(0);
    ARQ::ARQ arq(mock, 1);
    ASSERT_EQ(arq.initializeCC1101(), ARQ::STATUS_OK);

    uint8_t payload[42] = {0};
    EXPECT_EQ(arq.startSendData(payload, 42, 2), ARQ::STATUS_INVALID_SIZE);
}

TEST(Arq, ReceiveDeliversDataAndAcks) {
    NiceMock<MockRadio> mock;
    ARQ::ARQ arq(mock, 2);
    ASSERT_EQ(arq.initializeCC1101(), ARQ::STATUS_OK);

    EXPECT_CALL(mock, startReceive(2)).WillRepeatedly(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(mock, hasRxPacket()).WillRepeatedly(Return(true));
    EXPECT_CALL(mock, readData(_, _, _))
        .WillRepeatedly(Invoke([](uint8_t* data, size_t length, size_t* read) {
            fillDataFrame(data, length, read, 5);
            return ARQ::RadioStatus::Ok;
        }));
    EXPECT_CALL(mock, getRssi()).WillRepeatedly(Return(-60));
    EXPECT_CALL(mock, getLqi()).WillRepeatedly(Return(30));
    EXPECT_CALL(mock, transmit(_, _, _)).WillRepeatedly(Return(ARQ::RadioStatus::Ok));

    EXPECT_EQ(arq.startReceiveData(2), ARQ::STATUS_OK);
    EXPECT_EQ(arq.poll(), ARQ::STATUS_OK);
    ASSERT_TRUE(arq.available());

    ARQ::Message message;
    uint8_t buffer[16];
    EXPECT_EQ(arq.readMessage(message, buffer, sizeof(buffer)), ARQ::STATUS_OK);
    EXPECT_EQ(message.length, 4);
    EXPECT_EQ(message.source, 1);
    EXPECT_EQ(message.sequence, 5);
    EXPECT_EQ(std::memcmp(buffer, "\x01\x02\x03\x04", 4), 0);
    EXPECT_EQ(arq.getLastRSSI(), -60);
    EXPECT_EQ(arq.getLastLQI(), 30);
}

TEST(Arq, ReceiveRejectsWrongVersion) {
    NiceMock<MockRadio> mock;
    ARQ::ARQ arq(mock, 2);
    ASSERT_EQ(arq.initializeCC1101(), ARQ::STATUS_OK);

    EXPECT_CALL(mock, startReceive(2)).WillRepeatedly(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(mock, hasRxPacket()).WillOnce(Return(true));
    EXPECT_CALL(mock, readData(_, _, _))
        .WillOnce(Invoke([](uint8_t* data, size_t length, size_t* read) {
            (void)length;
            data[0] = 2; // unknown protocol version
            data[1] = 1;
            data[2] = ARQ::DATA_FRAME;
            data[3] = 1;
            data[4] = 0;
            data[5] = 4;
            data[6] = 0;
            *read = 11;
            return ARQ::RadioStatus::Ok;
        }));
    EXPECT_CALL(mock, transmit(_, _, _)).Times(0);

    EXPECT_EQ(arq.startReceiveData(2), ARQ::STATUS_OK);
    EXPECT_EQ(arq.poll(), ARQ::STATUS_ERROR);
    EXPECT_FALSE(arq.available());
}

TEST(Arq, InitializeRejectsInvalidPacketLength) {
    NiceMock<MockRadio> invalidMock;
    EXPECT_CALL(invalidMock, begin()).Times(0);

    ARQ::ARQ invalidArq(invalidMock, 1);
    EXPECT_EQ(invalidArq.initializeCC1101(0), ARQ::STATUS_INVALID_PARAM);
    EXPECT_EQ(invalidArq.initializeCC1101(7), ARQ::STATUS_INVALID_PARAM);
    EXPECT_EQ(invalidArq.initializeCC1101(66), ARQ::STATUS_INVALID_PARAM);

    NiceMock<MockRadio> minMock;
    EXPECT_CALL(minMock, begin()).WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(minMock, setPacketLengthMode(ARQ::PacketLengthMode::Fixed, 8));
    ARQ::ARQ minArq(minMock, 1);
    EXPECT_EQ(minArq.initializeCC1101(8), ARQ::STATUS_OK);

    NiceMock<MockRadio> maxMock;
    EXPECT_CALL(maxMock, begin()).WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(maxMock, setPacketLengthMode(ARQ::PacketLengthMode::Fixed, 65));
    ARQ::ARQ maxArq(maxMock, 1);
    EXPECT_EQ(maxArq.initializeCC1101(65), ARQ::STATUS_OK);
}

TEST(Arq, InitializeReturnsInvalidParamOnRadioConfigFailure) {
    for (int failStep = 0; failStep < 7; ++failStep) {
        NiceMock<MockRadio> mock;
        EXPECT_CALL(mock, begin()).WillOnce(Return(ARQ::RadioStatus::Ok));
        EXPECT_CALL(mock, setReceiveAction(_, _)).Times(0);

        const auto statusFor = [failStep](int step) {
            return (step == failStep) ? ARQ::RadioStatus::InvalidParam : ARQ::RadioStatus::Ok;
        };
        ON_CALL(mock, setFrequency(_)).WillByDefault(Return(statusFor(0)));
        ON_CALL(mock, setFrequencyDeviation(_)).WillByDefault(Return(statusFor(1)));
        ON_CALL(mock, setRxBandwidth(_)).WillByDefault(Return(statusFor(2)));
        ON_CALL(mock, setDataRate(_)).WillByDefault(Return(statusFor(3)));
        ON_CALL(mock, setPreambleLength(_)).WillByDefault(Return(statusFor(4)));
        ON_CALL(mock, setManchester(_)).WillByDefault(Return(statusFor(5)));
        ON_CALL(mock, setFec(_)).WillByDefault(Return(statusFor(6)));

        ARQ::ARQ arq(mock, 1);
        EXPECT_EQ(arq.initializeCC1101(), ARQ::STATUS_INVALID_PARAM) << "failStep=" << failStep;
    }
}

TEST(Arq, StartSendDataBoundary40Vs41Payload) {
    NiceMock<MockRadio> okMock;
    ARQ::ARQ okArq(okMock, 1);
    ASSERT_EQ(okArq.initializeCC1101(), ARQ::STATUS_OK);

    uint8_t encodedLenLow = 0;
    uint8_t encodedLenHigh = 0xFF;
    EXPECT_CALL(okMock, transmitWithCca(_, 47, 2, 5))
        .WillOnce(
            Invoke([&](const uint8_t* data, size_t length, uint8_t target, uint8_t maxRetries) {
                (void)length;
                (void)target;
                (void)maxRetries;
                encodedLenLow = data[5];
                encodedLenHigh = data[6];
                return ARQ::RadioStatus::Ok;
            }));
    EXPECT_CALL(okMock, startReceive(1)).WillOnce(Return(ARQ::RadioStatus::Ok));

    uint8_t payload[41] = {0};
    EXPECT_EQ(okArq.startSendData(payload, 40, 2), ARQ::STATUS_OK);
    EXPECT_EQ(encodedLenLow, 40);
    EXPECT_EQ(encodedLenHigh, 0);
    EXPECT_EQ(okArq.getState(), ARQ::RadioState::WAITING_ACK);

    NiceMock<MockRadio> errMock;
    EXPECT_CALL(errMock, transmitWithCca(_, _, _, _)).Times(0);
    ARQ::ARQ errArq(errMock, 1);
    ASSERT_EQ(errArq.initializeCC1101(), ARQ::STATUS_OK);

    EXPECT_EQ(errArq.startSendData(payload, 41, 2), ARQ::STATUS_INVALID_SIZE);
    EXPECT_EQ(errArq.getState(), ARQ::RadioState::IDLE);
    EXPECT_EQ(errArq.startSendData(nullptr, 4, 2), ARQ::STATUS_INVALID_PARAM);
    EXPECT_EQ(errArq.getState(), ARQ::RadioState::IDLE);
}

TEST(Arq, StartSendDataBusyInWaitingAckAndPreemptsReceiving) {
    NiceMock<MockRadio> mock;
    ARQ::ARQ arq(mock, 1);
    ASSERT_EQ(arq.initializeCC1101(), ARQ::STATUS_OK);

    EXPECT_CALL(mock, transmitWithCca(_, 47, 2, 5)).WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(mock, startReceive(1)).WillOnce(Return(ARQ::RadioStatus::Ok));
    uint8_t payload[4] = {1, 2, 3, 4};
    ASSERT_EQ(arq.startSendData(payload, 4, 2), ARQ::STATUS_OK);
    ASSERT_EQ(arq.getState(), ARQ::RadioState::WAITING_ACK);

    EXPECT_CALL(mock, idle()).Times(0);
    EXPECT_CALL(mock, transmitWithCca(_, _, _, _)).Times(0);
    EXPECT_EQ(arq.startSendData(payload, 4, 2), ARQ::STATUS_BUSY);
    EXPECT_EQ(arq.getState(), ARQ::RadioState::WAITING_ACK);

    NiceMock<MockRadio> rxMock;
    ARQ::ARQ rxArq(rxMock, 1);
    ASSERT_EQ(rxArq.initializeCC1101(), ARQ::STATUS_OK);
    EXPECT_CALL(rxMock, startReceive(1)).Times(2).WillRepeatedly(Return(ARQ::RadioStatus::Ok));
    ASSERT_EQ(rxArq.startReceiveData(1), ARQ::STATUS_OK);
    ASSERT_EQ(rxArq.getState(), ARQ::RadioState::RECEIVING);

    EXPECT_CALL(rxMock, idle()).Times(1);
    EXPECT_CALL(rxMock, transmitWithCca(_, 47, 2, 5)).WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_EQ(rxArq.startSendData(payload, 4, 2), ARQ::STATUS_OK);
    EXPECT_EQ(rxArq.getState(), ARQ::RadioState::WAITING_ACK);

    NiceMock<MockRadio> busyMock;
    ARQ::ARQ busyArq(busyMock, 1);
    ASSERT_EQ(busyArq.initializeCC1101(), ARQ::STATUS_OK);
    EXPECT_CALL(busyMock, startReceive(1)).Times(1).WillOnce(Return(ARQ::RadioStatus::Ok));
    ASSERT_EQ(busyArq.startReceiveData(1), ARQ::STATUS_OK);
    EXPECT_CALL(busyMock, idle()).Times(2);
    EXPECT_CALL(busyMock, transmitWithCca(_, 47, 2, 5))
        .WillOnce(Return(ARQ::RadioStatus::ChannelBusy));
    EXPECT_EQ(busyArq.startSendData(payload, 4, 2), ARQ::STATUS_CHANNEL_BUSY);
    EXPECT_EQ(busyArq.getState(), ARQ::RadioState::IDLE);
}

TEST(Arq, StartReceiveDataBusyAndError) {
    NiceMock<MockRadio> mock;
    ARQ::ARQ arq(mock, 1);
    ASSERT_EQ(arq.initializeCC1101(), ARQ::STATUS_OK);

    EXPECT_CALL(mock, startReceive(2)).WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_EQ(arq.startReceiveData(2), ARQ::STATUS_OK);
    EXPECT_EQ(arq.getState(), ARQ::RadioState::RECEIVING);
    EXPECT_EQ(arq.getLocalAddress(), 2);

    EXPECT_CALL(mock, startReceive(_)).Times(0);
    EXPECT_EQ(arq.startReceiveData(3), ARQ::STATUS_BUSY);
    EXPECT_EQ(arq.getLocalAddress(), 2);

    NiceMock<MockRadio> waitMock;
    ARQ::ARQ waitArq(waitMock, 1);
    ASSERT_EQ(waitArq.initializeCC1101(), ARQ::STATUS_OK);
    EXPECT_CALL(waitMock, transmitWithCca(_, 47, 2, 5)).WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(waitMock, startReceive(1)).WillOnce(Return(ARQ::RadioStatus::Ok));
    uint8_t payload[2] = {0xAA, 0xBB};
    ASSERT_EQ(waitArq.startSendData(payload, 2, 2), ARQ::STATUS_OK);
    EXPECT_EQ(waitArq.startReceiveData(), ARQ::STATUS_BUSY);

    NiceMock<MockRadio> errMock;
    ARQ::ARQ errArq(errMock, 1);
    ASSERT_EQ(errArq.initializeCC1101(), ARQ::STATUS_OK);
    EXPECT_CALL(errMock, startReceive(2)).WillOnce(Return(ARQ::RadioStatus::Error));
    EXPECT_EQ(errArq.startReceiveData(2), ARQ::STATUS_ERROR);
    EXPECT_EQ(errArq.getState(), ARQ::RadioState::IDLE);
}

TEST(Arq, WaitingAckIgnoresMismatchedAndNonAckFrames) {
    NiceMock<MockRadio> mock;
    ARQ::ARQ arq(mock, 1);
    ASSERT_EQ(arq.initializeCC1101(), ARQ::STATUS_OK);

    EXPECT_CALL(mock, transmitWithCca(_, 47, 2, 5)).WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(mock, startReceive(1)).Times(5).WillRepeatedly(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(mock, hasRxPacket()).Times(5).WillRepeatedly(Return(true));

    int callIndex = 0;
    EXPECT_CALL(mock, readData(_, _, _))
        .Times(5)
        .WillRepeatedly(Invoke([&](uint8_t* data, size_t length, size_t* read) {
            (void)length;
            switch (callIndex++) {
            case 0:
                fillFrame(data, read, 3, ARQ::ACK, 1, 0); // wrong source
                break;
            case 1:
                fillFrame(data, read, 2, ARQ::ACK, 2, 0); // wrong sequence
                break;
            case 2:
                fillFrame(data, read, 2, ARQ::DATA_FRAME, 1, 0); // wrong type: DATA_FRAME
                break;
            case 3:
                fillFrame(data, read, 2, ARQ::NACK, 1, 0); // wrong type: NACK
                break;
            default:
                fillFrame(data, read, 2, ARQ::ACK, 1, 0); // matching ACK
                break;
            }
            return ARQ::RadioStatus::Ok;
        }));
    EXPECT_CALL(mock, idle()).Times(1);

    uint8_t payload[4] = {1, 2, 3, 4};
    ASSERT_EQ(arq.startSendData(payload, 4, 2), ARQ::STATUS_OK);

    for (int i = 0; i < 4; ++i) {
        EXPECT_EQ(arq.poll(1000), ARQ::STATUS_BUSY);
        EXPECT_EQ(arq.getState(), ARQ::RadioState::WAITING_ACK);
        EXPECT_EQ(arq.getTxSuccessCount(), 0u);
    }

    EXPECT_EQ(arq.poll(1000), ARQ::STATUS_OK);
    EXPECT_EQ(arq.getState(), ARQ::RadioState::IDLE);
    EXPECT_EQ(arq.getTxSuccessCount(), 1u);
}

TEST(Arq, WaitingAckRetryHandlesChannelBusyAndError) {
    NiceMock<MockRadio> busyMock;
    ARQ::ARQ busyArq(busyMock, 1);
    ASSERT_EQ(busyArq.initializeCC1101(), ARQ::STATUS_OK);

    EXPECT_CALL(busyMock, transmitWithCca(_, 47, 2, 5)).WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(busyMock, transmitWithCca(_, 47, 2, 3))
        .Times(2)
        .WillRepeatedly(Return(ARQ::RadioStatus::ChannelBusy));
    EXPECT_CALL(busyMock, startReceive(1)).Times(3).WillRepeatedly(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(busyMock, idle()).Times(1);

    uint8_t payload[4] = {1, 2, 3, 4};
    ASSERT_EQ(busyArq.startSendData(payload, 4, 2), ARQ::STATUS_OK);
    EXPECT_EQ(busyArq.poll(0), ARQ::STATUS_BUSY);
    EXPECT_EQ(busyArq.getState(), ARQ::RadioState::WAITING_ACK);
    EXPECT_EQ(busyArq.poll(0), ARQ::STATUS_BUSY);
    EXPECT_EQ(busyArq.getState(), ARQ::RadioState::WAITING_ACK);
    EXPECT_EQ(busyArq.poll(0), ARQ::STATUS_TIMEOUT);
    EXPECT_EQ(busyArq.getTxTimeoutCount(), 1u);
    EXPECT_EQ(busyArq.getTxRetryCount(), 2u);
    EXPECT_EQ(busyArq.getState(), ARQ::RadioState::IDLE);

    NiceMock<MockRadio> errMock;
    ARQ::ARQ errArq(errMock, 1);
    ASSERT_EQ(errArq.initializeCC1101(), ARQ::STATUS_OK);

    EXPECT_CALL(errMock, transmitWithCca(_, 47, 2, 5)).WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(errMock, transmitWithCca(_, 47, 2, 3)).WillOnce(Return(ARQ::RadioStatus::Error));
    EXPECT_CALL(errMock, startReceive(1)).WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(errMock, idle()).Times(1);

    ASSERT_EQ(errArq.startSendData(payload, 4, 2), ARQ::STATUS_OK);
    EXPECT_EQ(errArq.poll(0), ARQ::STATUS_ERROR);
    EXPECT_EQ(errArq.getState(), ARQ::RadioState::IDLE);
}

TEST(Arq, ReceivingHandlesReadErrorOversizeAndNonDataFrames) {
    NiceMock<MockRadio> mock;
    ARQ::ARQ arq(mock, 2);
    ASSERT_EQ(arq.initializeCC1101(), ARQ::STATUS_OK);

    EXPECT_CALL(mock, startReceive(2)).WillRepeatedly(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(mock, hasRxPacket()).WillRepeatedly(Return(true));
    ASSERT_EQ(arq.startReceiveData(2), ARQ::STATUS_OK);

    // (a) readData error and short frame < HEADER_SIZE
    EXPECT_CALL(mock, transmit(_, _, _)).Times(0);
    EXPECT_CALL(mock, readData(_, _, _))
        .WillOnce(Return(ARQ::RadioStatus::Error))
        .WillOnce(Invoke([](const uint8_t* data, size_t length, size_t* read) {
            (void)data;
            (void)length;
            *read = 6;
            return ARQ::RadioStatus::Ok;
        }));
    EXPECT_EQ(arq.poll(), ARQ::STATUS_ERROR);
    EXPECT_FALSE(arq.available());
    EXPECT_EQ(arq.poll(), ARQ::STATUS_ERROR);
    EXPECT_FALSE(arq.available());

    // (b) DATA_FRAME with len = 41 (> 40)
    EXPECT_CALL(mock, readData(_, _, _))
        .WillOnce(Invoke([](uint8_t* data, size_t length, size_t* read) {
            (void)length;
            fillFrame(data, read, 1, ARQ::DATA_FRAME, 1, 41);
            return ARQ::RadioStatus::Ok;
        }));
    EXPECT_EQ(arq.poll(), ARQ::STATUS_INVALID_SIZE);
    EXPECT_FALSE(arq.available());

    // (c) DATA_FRAME with len = 40 (exact max payload)
    EXPECT_CALL(mock, readData(_, _, _))
        .WillOnce(Invoke([](uint8_t* data, size_t length, size_t* read) {
            (void)length;
            fillFrame(data, read, 1, ARQ::DATA_FRAME, 1, 40);
            return ARQ::RadioStatus::Ok;
        }));
    EXPECT_CALL(mock, transmit(_, ARQ::HEADER_SIZE, 1)).WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_EQ(arq.poll(), ARQ::STATUS_OK);
    ASSERT_TRUE(arq.available());
    ARQ::Message msg;
    uint8_t buf[40] = {0};
    ASSERT_EQ(arq.readMessage(msg, buf, sizeof(buf)), ARQ::STATUS_OK);
    EXPECT_EQ(msg.length, 40);

    // (d) valid-version NACK and ACK frames are ignored without ACK reply
    EXPECT_CALL(mock, transmit(_, _, _)).Times(0);
    EXPECT_CALL(mock, readData(_, _, _))
        .WillOnce(Invoke([](uint8_t* data, size_t length, size_t* read) {
            (void)length;
            fillFrame(data, read, 1, ARQ::NACK, 2, 0);
            return ARQ::RadioStatus::Ok;
        }))
        .WillOnce(Invoke([](uint8_t* data, size_t length, size_t* read) {
            (void)length;
            fillFrame(data, read, 1, ARQ::ACK, 3, 0);
            return ARQ::RadioStatus::Ok;
        }));
    EXPECT_EQ(arq.poll(), ARQ::STATUS_BUSY);
    EXPECT_FALSE(arq.available());
    EXPECT_EQ(arq.poll(), ARQ::STATUS_BUSY);
    EXPECT_FALSE(arq.available());
}

TEST(Arq, ReceivingDuplicateSameSourceVsDifferentSource) {
    NiceMock<MockRadio> mock;
    ARQ::ARQ arq(mock, 2);
    ASSERT_EQ(arq.initializeCC1101(), ARQ::STATUS_OK);

    EXPECT_CALL(mock, startReceive(2)).WillRepeatedly(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(mock, hasRxPacket()).WillRepeatedly(Return(true));

    int callIndex = 0;
    EXPECT_CALL(mock, readData(_, _, _))
        .Times(3)
        .WillRepeatedly(Invoke([&](uint8_t* data, size_t length, size_t* read) {
            (void)length;
            ARQ::address_t const src = (callIndex++ < 2) ? 1 : 3;
            fillFrame(data, read, src, ARQ::DATA_FRAME, 5, 4);
            return ARQ::RadioStatus::Ok;
        }));
    EXPECT_CALL(mock, transmit(_, ARQ::HEADER_SIZE, 1))
        .Times(2)
        .WillRepeatedly(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(mock, transmit(_, ARQ::HEADER_SIZE, 3))
        .Times(1)
        .WillOnce(Return(ARQ::RadioStatus::Ok));

    ASSERT_EQ(arq.startReceiveData(2), ARQ::STATUS_OK);
    EXPECT_EQ(arq.poll(), ARQ::STATUS_OK);
    ASSERT_TRUE(arq.available());
    ARQ::Message msg;
    uint8_t buf[16] = {0};
    ASSERT_EQ(arq.readMessage(msg, buf, sizeof(buf)), ARQ::STATUS_OK);
    EXPECT_EQ(msg.source, 1);

    EXPECT_EQ(arq.poll(), ARQ::STATUS_OK);
    EXPECT_FALSE(arq.available());

    EXPECT_EQ(arq.poll(), ARQ::STATUS_OK);
    ASSERT_TRUE(arq.available());
    ASSERT_EQ(arq.readMessage(msg, buf, sizeof(buf)), ARQ::STATUS_OK);
    EXPECT_EQ(msg.source, 3);
    EXPECT_EQ(msg.sequence, 5);
}

TEST(Arq, ReadMessageEdgeCases) {
    NiceMock<MockRadio> mock;
    ARQ::ARQ arq(mock, 2);
    ASSERT_EQ(arq.initializeCC1101(), ARQ::STATUS_OK);

    ARQ::Message msg;
    uint8_t buf[16] = {0};
    EXPECT_EQ(arq.readMessage(msg, buf, sizeof(buf)), ARQ::STATUS_BUSY);

    EXPECT_CALL(mock, startReceive(2)).WillRepeatedly(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(mock, hasRxPacket()).WillRepeatedly(Return(true));
    EXPECT_CALL(mock, transmit(_, ARQ::HEADER_SIZE, 1))
        .WillRepeatedly(Return(ARQ::RadioStatus::Ok));
    ASSERT_EQ(arq.startReceiveData(2), ARQ::STATUS_OK);

    // Zero-length DATA_FRAME
    EXPECT_CALL(mock, readData(_, _, _))
        .WillOnce(Invoke([](uint8_t* data, size_t length, size_t* read) {
            (void)length;
            fillFrame(data, read, 1, ARQ::DATA_FRAME, 1, 0);
            return ARQ::RadioStatus::Ok;
        }));
    EXPECT_EQ(arq.poll(), ARQ::STATUS_OK);
    ASSERT_TRUE(arq.available());
    EXPECT_EQ(arq.readMessage(msg, buf, sizeof(buf)), ARQ::STATUS_OK);
    EXPECT_EQ(msg.length, 0);
    EXPECT_FALSE(arq.available());

    // nullptr outPayloadBuffer aliases internal rxPayloadBuffer
    EXPECT_CALL(mock, readData(_, _, _))
        .WillOnce(Invoke([](uint8_t* data, size_t length, size_t* read) {
            (void)length;
            fillFrame(data, read, 1, ARQ::DATA_FRAME, 2, 4);
            return ARQ::RadioStatus::Ok;
        }));
    EXPECT_EQ(arq.poll(), ARQ::STATUS_OK);
    ASSERT_TRUE(arq.available());
    EXPECT_EQ(arq.readMessage(msg), ARQ::STATUS_OK);
    EXPECT_EQ(msg.length, 4);
    EXPECT_NE(msg.payload, nullptr);
    EXPECT_FALSE(arq.available());

    EXPECT_CALL(mock, readData(_, _, _))
        .WillOnce(Invoke([](uint8_t* data, size_t length, size_t* read) {
            (void)length;
            fillFrame(data, read, 1, ARQ::DATA_FRAME, 3, 4);
            return ARQ::RadioStatus::Ok;
        }));
    EXPECT_EQ(arq.poll(), ARQ::STATUS_OK);
    ASSERT_TRUE(arq.available());
    uint8_t small[2] = {0xAA, 0xBB};
    EXPECT_EQ(arq.readMessage(msg, small, sizeof(small)), ARQ::STATUS_OK);
    EXPECT_EQ(small[0], 0xAA);
    EXPECT_EQ(small[1], 0xBB);
    EXPECT_FALSE(arq.available());
}

TEST(Arq, DisableCcaUsesTransmitInsteadOfTransmitWithCca) {
    NiceMock<MockRadio> mock;
    ARQ::ARQ arq(mock, 1);
    ASSERT_EQ(arq.initializeCC1101(), ARQ::STATUS_OK);

    arq.enableCca(false);

    EXPECT_CALL(mock, transmitWithCca(_, _, _, _)).Times(0);
    EXPECT_CALL(mock, transmit(_, 47, 2)).Times(2).WillRepeatedly(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(mock, startReceive(1)).Times(2).WillRepeatedly(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(mock, hasRxPacket()).WillOnce(Return(false)).WillOnce(Return(true));
    EXPECT_CALL(mock, readData(_, _, _))
        .WillOnce(Invoke([](uint8_t* data, size_t length, size_t* read) {
            (void)length;
            fillFrame(data, read, 2, ARQ::ACK, 1, 0);
            return ARQ::RadioStatus::Ok;
        }));
    EXPECT_CALL(mock, idle()).Times(1);

    uint8_t payload[4] = {1, 2, 3, 4};
    ASSERT_EQ(arq.startSendData(payload, 4, 2), ARQ::STATUS_OK);
    EXPECT_EQ(arq.poll(0), ARQ::STATUS_BUSY);
    EXPECT_EQ(arq.poll(1000), ARQ::STATUS_OK);
    EXPECT_EQ(arq.getTxSuccessCount(), 1u);
}

TEST(Arq, SleepAndAutoWakeOnSendOrReceive) {
    NiceMock<MockRadio> mock;
    ARQ::ARQ arq(mock, 1);
    ASSERT_EQ(arq.initializeCC1101(), ARQ::STATUS_OK);

    EXPECT_CALL(mock, sleep()).Times(1);
    EXPECT_EQ(arq.sleep(), ARQ::STATUS_OK);
    EXPECT_EQ(arq.getState(), ARQ::RadioState::SLEEPING);

    // Calling sleep() when already sleeping is a no-op.
    EXPECT_EQ(arq.sleep(), ARQ::STATUS_OK);
    EXPECT_EQ(arq.poll(), ARQ::STATUS_OK);

    // startSendData() wakes the radio before transmitting.
    EXPECT_CALL(mock, wakeUp()).Times(1);
    EXPECT_CALL(mock, transmitWithCca(_, 47, 2, _)).WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(mock, startReceive(1)).WillOnce(Return(ARQ::RadioStatus::Ok));
    uint8_t payload[4] = {1, 2, 3, 4};
    ASSERT_EQ(arq.startSendData(payload, 4, 2), ARQ::STATUS_OK);
    EXPECT_EQ(arq.getState(), ARQ::RadioState::WAITING_ACK);

    // Cannot sleep while awaiting an ACK.
    EXPECT_CALL(mock, sleep()).Times(0);
    EXPECT_EQ(arq.sleep(), ARQ::STATUS_BUSY);
    EXPECT_EQ(arq.getState(), ARQ::RadioState::WAITING_ACK);

    // Complete ACK handshake, then sleep and wake via startReceiveData().
    EXPECT_CALL(mock, hasRxPacket()).WillOnce(Return(true));
    EXPECT_CALL(mock, readData(_, _, _))
        .WillOnce(Invoke([](uint8_t* data, size_t length, size_t* read) {
            (void)length;
            fillFrame(data, read, 2, ARQ::ACK, 1, 0);
            return ARQ::RadioStatus::Ok;
        }));
    EXPECT_CALL(mock, idle()).Times(1);
    ASSERT_EQ(arq.poll(1000), ARQ::STATUS_OK);

    EXPECT_CALL(mock, sleep()).Times(1);
    ASSERT_EQ(arq.sleep(), ARQ::STATUS_OK);
    EXPECT_EQ(arq.getState(), ARQ::RadioState::SLEEPING);

    EXPECT_CALL(mock, wakeUp()).Times(1);
    EXPECT_CALL(mock, startReceive(1)).WillOnce(Return(ARQ::RadioStatus::Ok));
    ASSERT_EQ(arq.startReceiveData(1), ARQ::STATUS_OK);
    EXPECT_EQ(arq.getState(), ARQ::RadioState::RECEIVING);
}

namespace {

int gTestIsrCallbackCount = 0;

void recordPacketInterrupt() {
    gTestIsrCallbackCount++;
}

} // namespace

TEST(Arq, PacketInterruptCallbackFiresOnIsr) {
    NiceMock<MockRadio> mock;
    void (*capturedIsr)() = nullptr;
    ON_CALL(mock, setReceiveAction(_, ARQ::GdoPin::Gdo0))
        .WillByDefault(Invoke([&](void (*fn)(), ARQ::GdoPin pin) {
            (void)pin;
            capturedIsr = fn;
        }));

    gTestIsrCallbackCount = 0;
    ARQ::ARQ arq(mock, 2);
    arq.setPacketInterruptCallback(recordPacketInterrupt);
    ASSERT_EQ(arq.initializeCC1101(), ARQ::STATUS_OK);
    ASSERT_EQ(arq.startReceiveData(2), ARQ::STATUS_OK);
    ASSERT_NE(capturedIsr, nullptr);

    capturedIsr();
    EXPECT_EQ(gTestIsrCallbackCount, 1);

    ON_CALL(mock, hasRxPacket()).WillByDefault(Return(false));
    EXPECT_CALL(mock, readData(_, _, _))
        .WillOnce(Invoke([](uint8_t* data, size_t length, size_t* read) {
            (void)length;
            fillFrame(data, read, 1, ARQ::DATA_FRAME, 7, 4);
            return ARQ::RadioStatus::Ok;
        }));
    EXPECT_CALL(mock, transmit(_, ARQ::HEADER_SIZE, 1)).WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(mock, startReceive(2)).WillOnce(Return(ARQ::RadioStatus::Ok));

    EXPECT_EQ(arq.poll(), ARQ::STATUS_OK);
    EXPECT_TRUE(arq.available());
}

namespace {

uint32_t gFakeMillis = 0;

uint32_t fakeClock() {
    return gFakeMillis;
}

} // namespace

TEST(Arq, AckReceiptCapturesRssiAndLqi) {
    NiceMock<MockRadio> mock;
    gFakeMillis = 1000;
    ARQ::ARQ arq(mock, 1, fakeClock);
    ASSERT_EQ(arq.initializeCC1101(), ARQ::STATUS_OK);

    EXPECT_CALL(mock, transmitWithCca(_, 47, 2, 5)).WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(mock, startReceive(1)).WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(mock, hasRxPacket()).WillOnce(Return(true));
    EXPECT_CALL(mock, readData(_, _, _))
        .WillOnce(Invoke([](uint8_t* data, size_t length, size_t* read) {
            (void)length;
            fillFrame(data, read, 2, ARQ::ACK, 1, 0);
            return ARQ::RadioStatus::Ok;
        }));
    EXPECT_CALL(mock, getRssi()).WillOnce(Return(-52));
    EXPECT_CALL(mock, getLqi()).WillOnce(Return(41));
    EXPECT_CALL(mock, idle()).Times(1);

    uint8_t payload[4] = {1, 2, 3, 4};
    ASSERT_EQ(arq.startSendData(payload, 4, 2), ARQ::STATUS_OK);
    gFakeMillis = 1045;
    EXPECT_EQ(arq.poll(1000), ARQ::STATUS_OK);
    EXPECT_EQ(arq.getLastRSSI(), -52);
    EXPECT_EQ(arq.getLastLQI(), 41);
    EXPECT_EQ(arq.getLastRTT(), 45u);
}

TEST(Arq, WaitingAckChannelBusyRefreshesTimeoutBeforeNextRetry) {
    NiceMock<MockRadio> mock;
    gFakeMillis = 500;
    ARQ::ARQ arq(mock, 1, fakeClock);
    ASSERT_EQ(arq.initializeCC1101(), ARQ::STATUS_OK);

    ON_CALL(mock, hasRxPacket()).WillByDefault(Return(false));
    EXPECT_CALL(mock, transmitWithCca(_, 47, 2, 5)).WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(mock, startReceive(1)).WillOnce(Return(ARQ::RadioStatus::Ok));

    uint8_t payload[4] = {1, 2, 3, 4};
    ASSERT_EQ(arq.startSendData(payload, 4, 2), ARQ::STATUS_OK);
    ::testing::Mock::VerifyAndClearExpectations(&mock);

    // First timeout at t=1500 triggers retry 1, which hits ChannelBusy.
    gFakeMillis = 1500;
    EXPECT_CALL(mock, transmitWithCca(_, 47, 2, 3)).WillOnce(Return(ARQ::RadioStatus::ChannelBusy));
    EXPECT_CALL(mock, startReceive(1)).WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_EQ(arq.poll(1000), ARQ::STATUS_BUSY);
    EXPECT_EQ(arq.getTxRetryCount(), 1u);
    EXPECT_EQ(arq.getState(), ARQ::RadioState::WAITING_ACK);
    ::testing::Mock::VerifyAndClearExpectations(&mock);

    // Polls before t=2500 must NOT retransmit because opStartTime was refreshed to 1500.
    EXPECT_CALL(mock, transmitWithCca(_, _, _, _)).Times(0);
    gFakeMillis = 2000;
    EXPECT_EQ(arq.poll(1000), ARQ::STATUS_BUSY);
    gFakeMillis = 2499;
    EXPECT_EQ(arq.poll(1000), ARQ::STATUS_BUSY);
    EXPECT_EQ(arq.getTxRetryCount(), 1u);
    ::testing::Mock::VerifyAndClearExpectations(&mock);

    // Once full 1000 ms elapses (t=2500), retry 2 fires cleanly.
    gFakeMillis = 2500;
    EXPECT_CALL(mock, transmitWithCca(_, 47, 2, 3)).WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(mock, startReceive(1)).WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_EQ(arq.poll(1000), ARQ::STATUS_BUSY);
    EXPECT_EQ(arq.getTxRetryCount(), 2u);
    EXPECT_EQ(arq.getState(), ARQ::RadioState::WAITING_ACK);
}

TEST(TxLink, SubmitSuccessDeliversAndSleeps) {
    NiceMock<MockRadio> mock;
    gFakeMillis = 1000;
    ARQ::ARQ arq(mock, 1, fakeClock);
    ASSERT_EQ(arq.initializeCC1101(), ARQ::STATUS_OK);

    ARQ::TxLinkController link(arq, 2);
    const uint8_t payload[4] = {10, 20, 30, 40};
    EXPECT_TRUE(link.submit(payload, sizeof(payload)));
    EXPECT_TRUE(link.hasPending());

    EXPECT_CALL(mock, transmitWithCca(_, 47, 2, 5)).WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(mock, startReceive(1)).WillOnce(Return(ARQ::RadioStatus::Ok));

    ARQ::TxLinkStepResult step = link.poll(1000);
    EXPECT_FALSE(step.delivered);
    EXPECT_FALSE(step.dropped);
    EXPECT_EQ(link.phase(), ARQ::SendPhase::Transmitting);
    EXPECT_FALSE(link.hasPending());

    // Simulate ACK received for seq 1.
    ARQ::byte ackFrame[7] = {
        ARQ::PROTOCOL_VERSION, 2, ARQ::ACK, 1, 0, 0, 0,
    };
    EXPECT_CALL(mock, hasRxPacket()).WillOnce(Return(true));
    EXPECT_CALL(mock, readData(_, ARQ::HEADER_SIZE, _))
        .WillOnce(Invoke([&](uint8_t* data, size_t length, size_t* read) {
            (void)length;
            std::memcpy(data, ackFrame, sizeof(ackFrame));
            *read = sizeof(ackFrame);
            return ARQ::RadioStatus::Ok;
        }));
    EXPECT_CALL(mock, sleep()).Times(1);

    step = link.poll(1100);
    EXPECT_TRUE(step.delivered);
    EXPECT_FALSE(step.dropped);
    EXPECT_EQ(link.phase(), ARQ::SendPhase::Idle);
    EXPECT_EQ(link.sentOk(), 1u);
    EXPECT_EQ(link.sentDropped(), 0u);
}

TEST(TxLink, NoAckDropsAfterTimeout) {
    NiceMock<MockRadio> mock;
    gFakeMillis = 1000;
    ARQ::ARQ arq(mock, 1, fakeClock);
    ASSERT_EQ(arq.initializeCC1101(), ARQ::STATUS_OK);

    ARQ::TxLinkConfig cfg;
    cfg.ackTimeoutMs = 500;
    cfg.maxAttempts = 1;
    ARQ::TxLinkController link(arq, 2, cfg);

    const uint8_t payload[4] = {1, 2, 3, 4};
    ASSERT_TRUE(link.submit(payload, sizeof(payload)));

    ON_CALL(mock, hasRxPacket()).WillByDefault(Return(false));
    ON_CALL(mock, transmitWithCca(_, _, _, _)).WillByDefault(Return(ARQ::RadioStatus::Ok));
    ON_CALL(mock, startReceive(1)).WillByDefault(Return(ARQ::RadioStatus::Ok));

    link.poll(1000);
    EXPECT_EQ(link.phase(), ARQ::SendPhase::Transmitting);

    // Exhaust ARQ's internal retries (MAX_RETRIES=3 -> 3 timeouts) to return ARQ to IDLE.

    ARQ::TxLinkStepResult step;
    for (int i = 1; i <= 3; ++i) {
        gFakeMillis = 1000 + (static_cast<uint32_t>(i) * 500);
        step = link.poll(gFakeMillis);
    }

    EXPECT_TRUE(step.dropped);
    EXPECT_STREQ(step.dropReason, "no_ack");
    EXPECT_FALSE(step.requestReinit);
    EXPECT_EQ(link.phase(), ARQ::SendPhase::Dropped);
    EXPECT_EQ(link.sentDropped(), 1u);

    // Next poll transitions Dropped -> Idle.
    step = link.poll(gFakeMillis + 1);
    EXPECT_EQ(link.phase(), ARQ::SendPhase::Idle);
}

TEST(TxLink, ChannelBusyRetriesTwiceThenDrops) {
    NiceMock<MockRadio> mock;
    gFakeMillis = 100;
    ARQ::ARQ arq(mock, 1, fakeClock);
    ASSERT_EQ(arq.initializeCC1101(), ARQ::STATUS_OK);

    ARQ::TxLinkConfig cfg;
    cfg.maxBusyRetries = 2;
    cfg.backoffMs = 2000;
    ARQ::TxLinkController link(arq, 2, cfg);

    const uint8_t payload[2] = {0xAA, 0xBB};
    ASSERT_TRUE(link.submit(payload, sizeof(payload)));

    EXPECT_CALL(mock, transmitWithCca(_, 47, 2, 5))
        .Times(3)
        .WillRepeatedly(Return(ARQ::RadioStatus::ChannelBusy));

    // Attempt 1 -> RetryDelay.
    ARQ::TxLinkStepResult step = link.poll(100);
    EXPECT_FALSE(step.dropped);
    EXPECT_EQ(link.phase(), ARQ::SendPhase::RetryDelay);

    // Before backoffMs elapses, stays in RetryDelay.
    step = link.poll(2099);
    EXPECT_EQ(link.phase(), ARQ::SendPhase::RetryDelay);

    // Attempt 2 -> RetryDelay.
    step = link.poll(2100);
    EXPECT_FALSE(step.dropped);
    EXPECT_EQ(link.phase(), ARQ::SendPhase::RetryDelay);

    // Attempt 3 -> exceeds maxBusyRetries (2), drops as channel_busy.
    step = link.poll(4100);
    EXPECT_TRUE(step.dropped);
    EXPECT_STREQ(step.dropReason, "channel_busy");
    EXPECT_EQ(link.phase(), ARQ::SendPhase::Dropped);
    EXPECT_EQ(link.sentDropped(), 1u);
}

TEST(TxLink, ConsecutiveDropsTriggerRequestReinit) {
    NiceMock<MockRadio> mock;
    gFakeMillis = 100;
    ARQ::ARQ arq(mock, 1, fakeClock);
    ASSERT_EQ(arq.initializeCC1101(), ARQ::STATUS_OK);

    ARQ::TxLinkConfig cfg;
    cfg.maxBusyRetries = 0;
    cfg.reinitThreshold = 3;
    ARQ::TxLinkController link(arq, 2, cfg);

    ON_CALL(mock, transmitWithCca(_, _, _, _)).WillByDefault(Return(ARQ::RadioStatus::ChannelBusy));

    const uint8_t payload[2] = {1, 2};
    for (int i = 0; i < 2; ++i) {
        ASSERT_TRUE(link.submit(payload, sizeof(payload)));
        const ARQ::TxLinkStepResult step = link.poll(100 + (static_cast<uint32_t>(i) * 10));
        EXPECT_TRUE(step.dropped);
        EXPECT_FALSE(step.requestReinit);
        link.poll(101 + (static_cast<uint32_t>(i) * 10));
        EXPECT_EQ(link.phase(), ARQ::SendPhase::Idle);
    }

    ASSERT_TRUE(link.submit(payload, sizeof(payload)));
    const ARQ::TxLinkStepResult step = link.poll(200);
    EXPECT_TRUE(step.dropped);
    EXPECT_TRUE(step.requestReinit);
    EXPECT_EQ(link.sentDropped(), 3u);
}

TEST(TxLink, HardTimeoutStallTriggersRequestStallResync) {
    NiceMock<MockRadio> mock;
    gFakeMillis = 1000;
    ARQ::ARQ arq(mock, 1, fakeClock);
    ASSERT_EQ(arq.initializeCC1101(), ARQ::STATUS_OK);

    ARQ::TxLinkConfig cfg;
    cfg.ackTimeoutMs = 50000;
    cfg.hardTimeoutMs = 12000;
    cfg.reinitThreshold = 3;
    ARQ::TxLinkController link(arq, 2, cfg);

    const uint8_t payload[2] = {5, 6};
    ASSERT_TRUE(link.submit(payload, sizeof(payload)));

    EXPECT_CALL(mock, transmitWithCca(_, 47, 2, 5)).WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(mock, startReceive(1)).WillOnce(Return(ARQ::RadioStatus::Ok));
    EXPECT_CALL(mock, idle()).Times(1);
    EXPECT_CALL(mock, setPacketLengthMode(ARQ::PacketLengthMode::Fixed, ARQ::ACK_PACKET_LENGTH))
        .Times(1);
    EXPECT_CALL(mock, setPacketLengthMode(ARQ::PacketLengthMode::Fixed, 48)).Times(1);
    EXPECT_CALL(mock, sleep()).Times(1);
    ON_CALL(mock, hasRxPacket()).WillByDefault(Return(false));

    ARQ::TxLinkStepResult step = link.poll(1000);
    EXPECT_EQ(link.phase(), ARQ::SendPhase::Transmitting);

    // Advance past hardTimeoutMs while ARQ is still WAITING_ACK.
    gFakeMillis = 13001;
    step = link.poll(13001);
    EXPECT_TRUE(step.dropped);
    EXPECT_STREQ(step.dropReason, "stalled");
    EXPECT_FALSE(step.requestReinit);
    EXPECT_TRUE(step.requestStallResync);
    EXPECT_EQ(link.phase(), ARQ::SendPhase::Dropped);
    EXPECT_EQ(arq.getState(), ARQ::RadioState::SLEEPING);
}

TEST(Arq, ReinitializePreservesSequenceAndResetsStateOnFailure) {
    NiceMock<MockRadio> mock;
    ARQ::ARQ arq(mock, 1);
    ASSERT_EQ(arq.initializeCC1101(), ARQ::STATUS_OK);

    std::vector<uint8_t> capturedSeqs;
    EXPECT_CALL(mock, transmitWithCca(_, 47, 2, 5))
        .WillRepeatedly([&](uint8_t* data, size_t, uint8_t, uint8_t) {
            capturedSeqs.push_back(data[3]);
            return ARQ::RadioStatus::Ok;
        });
    EXPECT_CALL(mock, startReceive(1)).WillRepeatedly(Return(ARQ::RadioStatus::Ok));

    const uint8_t payload[2] = {0xAA, 0xBB};
    ASSERT_EQ(arq.startSendData(payload, sizeof(payload), 2), ARQ::STATUS_OK);
    ASSERT_EQ(arq.getState(), ARQ::RadioState::WAITING_ACK);
    ASSERT_EQ(capturedSeqs.size(), 1u);
    EXPECT_EQ(capturedSeqs[0], 1u);

    // Re-init failure resets state to IDLE instead of leaving WAITING_ACK stale.
    EXPECT_CALL(mock, begin()).WillOnce(Return(ARQ::RadioStatus::Error));
    EXPECT_EQ(arq.initializeCC1101(), ARQ::STATUS_CHIP_NOT_FOUND);
    EXPECT_EQ(arq.getState(), ARQ::RadioState::IDLE);

    // Successful re-init preserves monotonic sequence counter.
    EXPECT_CALL(mock, begin()).WillOnce(Return(ARQ::RadioStatus::Ok));
    ASSERT_EQ(arq.initializeCC1101(), ARQ::STATUS_OK);
    ASSERT_EQ(arq.startSendData(payload, sizeof(payload), 2), ARQ::STATUS_OK);
    ASSERT_EQ(capturedSeqs.size(), 2u);
    EXPECT_EQ(capturedSeqs[1], 2u);
}

TEST(TxLink, LastDeliveredClearsOnDropAndRecoversOnAck) {
    NiceMock<MockRadio> mock;
    gFakeMillis = 1000;
    ARQ::ARQ arq(mock, 1, fakeClock);
    ASSERT_EQ(arq.initializeCC1101(), ARQ::STATUS_OK);

    ARQ::TxLinkConfig cfg;
    cfg.ackTimeoutMs = 500;
    cfg.maxAttempts = 1;
    ARQ::TxLinkController link(arq, 2, cfg);

    EXPECT_FALSE(link.lastDelivered());

    const uint8_t payload[4] = {1, 2, 3, 4};
    ON_CALL(mock, transmitWithCca(_, _, _, _)).WillByDefault(Return(ARQ::RadioStatus::Ok));
    ON_CALL(mock, startReceive(1)).WillByDefault(Return(ARQ::RadioStatus::Ok));

    // First reading receives ACK (seq 1).
    ASSERT_TRUE(link.submit(payload, sizeof(payload)));
    link.poll(1000);
    ARQ::byte ack1[7] = {ARQ::PROTOCOL_VERSION, 2, ARQ::ACK, 1, 0, 0, 0};
    EXPECT_CALL(mock, hasRxPacket()).WillOnce(Return(true));
    EXPECT_CALL(mock, readData(_, ARQ::HEADER_SIZE, _))
        .WillOnce(Invoke([&](uint8_t* data, size_t length, size_t* read) {
            (void)length;
            std::memcpy(data, ack1, sizeof(ack1));
            *read = sizeof(ack1);
            return ARQ::RadioStatus::Ok;
        }));
    ARQ::TxLinkStepResult step = link.poll(1100);
    EXPECT_TRUE(step.delivered);
    EXPECT_TRUE(link.lastDelivered());
    EXPECT_EQ(link.sentOk(), 1u);

    // Second reading times out (no ACK); sentOk stays 1, but lastDelivered must clear.
    EXPECT_CALL(mock, hasRxPacket()).WillRepeatedly(Return(false));
    gFakeMillis = 2000;
    ASSERT_TRUE(link.submit(payload, sizeof(payload)));
    link.poll(2000);
    for (int i = 1; i <= 3; ++i) {
        gFakeMillis = 2000 + (static_cast<uint32_t>(i) * 500);
        step = link.poll(gFakeMillis);
    }
    EXPECT_TRUE(step.dropped);
    EXPECT_EQ(link.sentOk(), 1u);
    EXPECT_FALSE(link.lastDelivered());

    // Transition Dropped -> Idle, then deliver a third reading (seq 3).
    link.poll(gFakeMillis + 1);
    ::testing::Mock::VerifyAndClearExpectations(&mock);
    ON_CALL(mock, transmitWithCca(_, _, _, _)).WillByDefault(Return(ARQ::RadioStatus::Ok));
    ON_CALL(mock, startReceive(1)).WillByDefault(Return(ARQ::RadioStatus::Ok));

    gFakeMillis = 5000;
    ASSERT_TRUE(link.submit(payload, sizeof(payload)));
    link.poll(5000);
    ARQ::byte ack3[7] = {ARQ::PROTOCOL_VERSION, 2, ARQ::ACK, 3, 0, 0, 0};
    EXPECT_CALL(mock, hasRxPacket()).WillOnce(Return(true));
    EXPECT_CALL(mock, readData(_, ARQ::HEADER_SIZE, _))
        .WillOnce(Invoke([&](uint8_t* data, size_t length, size_t* read) {
            (void)length;
            std::memcpy(data, ack3, sizeof(ack3));
            *read = sizeof(ack3);
            return ARQ::RadioStatus::Ok;
        }));
    step = link.poll(5100);
    EXPECT_TRUE(step.delivered);
    EXPECT_TRUE(link.lastDelivered());
    EXPECT_EQ(link.sentOk(), 2u);
}

TEST(FakeRadioArq, ConfiguredPreambleAndContinuousRxInit) {
    FakeRadio radio;
    ARQ::ARQ arq(radio, 2);

    ASSERT_EQ(arq.initializeCC1101(), ARQ::STATUS_OK);
    EXPECT_TRUE(radio.isInitialized());
    EXPECT_EQ(radio.preambleBits(), ARQ::PREAMBLE_BITS);
    EXPECT_EQ(radio.iocfg0(), 0x01);
    EXPECT_EQ(radio.getMarcstate(), FakeRadio::kMarcIdle);
    EXPECT_EQ(arq.getRadioMarcstate(), FakeRadio::kMarcIdle);
    EXPECT_EQ(radio.setPreambleLength(40), ARQ::RadioStatus::InvalidParam);

    ASSERT_EQ(arq.startReceiveData(2), ARQ::STATUS_OK);
    EXPECT_EQ(arq.getState(), ARQ::RadioState::RECEIVING);
    EXPECT_EQ(radio.getMarcstate(), FakeRadio::kMarcRx);
    EXPECT_EQ(arq.getRadioMarcstate(), FakeRadio::kMarcRx);
    EXPECT_EQ(radio.iocfg0(), 0x01);
    EXPECT_EQ(radio.localAddress(), 2u);
}

TEST(FakeRadioArq, TwoNodeRoundTripWithTxLinkController) {
    FakeRadio controlRadio;
    FakeRadio baseRadio;
    controlRadio.connect(&baseRadio);
    baseRadio.connect(&controlRadio);
    controlRadio.setIsrEnabled(false);
    controlRadio.setAirQuality(-61, 28);
    baseRadio.setAirQuality(-48, 35);

    gFakeMillis = 1000;
    ARQ::ARQ controlArq(controlRadio, 1, fakeClock);
    ARQ::ARQ baseArq(baseRadio, 2, fakeClock);
    ASSERT_EQ(controlArq.initializeCC1101(), ARQ::STATUS_OK);
    // Initialize baseArq last so ARQ::instance routes GDO0 ISR callbacks to baseArq.
    ASSERT_EQ(baseArq.initializeCC1101(), ARQ::STATUS_OK);
    ASSERT_EQ(baseArq.startReceiveData(2), ARQ::STATUS_OK);
    ASSERT_EQ(baseRadio.getMarcstate(), FakeRadio::kMarcRx);

    ARQ::TxLinkController controlLink(controlArq, 2);
    const uint8_t payload[4] = {0x11, 0x22, 0x33, 0x44};
    ASSERT_TRUE(controlLink.submit(payload, sizeof(payload)));

    ARQ::TxLinkStepResult step = controlLink.poll(1000);
    EXPECT_FALSE(step.delivered);
    EXPECT_FALSE(step.dropped);
    EXPECT_EQ(controlLink.phase(), ARQ::SendPhase::Transmitting);
    EXPECT_EQ(controlArq.getState(), ARQ::RadioState::WAITING_ACK);
    EXPECT_EQ(controlRadio.getMarcstate(), FakeRadio::kMarcRx);
    EXPECT_EQ(baseRadio.getMarcstate(), FakeRadio::kMarcIdle);

    EXPECT_EQ(baseArq.poll(), ARQ::STATUS_OK);
    ASSERT_TRUE(baseArq.available());
    ARQ::Message rxMsg;
    uint8_t rxBuf[16] = {};
    ASSERT_EQ(baseArq.readMessage(rxMsg, rxBuf, sizeof(rxBuf)), ARQ::STATUS_OK);
    EXPECT_EQ(rxMsg.source, 1u);
    EXPECT_EQ(rxMsg.sequence, 1u);
    EXPECT_EQ(rxMsg.length, sizeof(payload));
    EXPECT_EQ(std::memcmp(rxBuf, payload, sizeof(payload)), 0);
    EXPECT_EQ(baseArq.getLastRSSI(), -61);
    EXPECT_EQ(baseArq.getLastLQI(), 28);
    EXPECT_EQ(baseArq.getRxDuplicateCount(), 0u);
    EXPECT_EQ(baseRadio.getMarcstate(), FakeRadio::kMarcRx);
    EXPECT_EQ(baseArq.getRadioMarcstate(), FakeRadio::kMarcRx);

    gFakeMillis = 1042;
    step = controlLink.poll(1042);
    EXPECT_TRUE(step.delivered);
    EXPECT_FALSE(step.dropped);
    EXPECT_EQ(controlLink.phase(), ARQ::SendPhase::Idle);
    EXPECT_EQ(controlLink.sentOk(), 1u);
    EXPECT_TRUE(controlLink.lastDelivered());
    EXPECT_EQ(controlArq.getLastRSSI(), -48);
    EXPECT_EQ(controlArq.getLastLQI(), 35);
    EXPECT_EQ(controlArq.getState(), ARQ::RadioState::SLEEPING);
    EXPECT_EQ(controlRadio.getMarcstate(), FakeRadio::kMarcSleep);
}

TEST(FakeRadioArq, DuplicateFrameIncrementsRxDuplicateCountAndReAcks) {
    FakeRadio controlRadio;
    FakeRadio baseRadio;
    controlRadio.connect(&baseRadio);
    baseRadio.connect(&controlRadio);
    controlRadio.setIsrEnabled(false);

    gFakeMillis = 1000;
    ARQ::ARQ controlArq(controlRadio, 1, fakeClock);
    ARQ::ARQ baseArq(baseRadio, 2, fakeClock);
    ASSERT_EQ(controlArq.initializeCC1101(), ARQ::STATUS_OK);
    ASSERT_EQ(baseArq.initializeCC1101(), ARQ::STATUS_OK);
    ASSERT_EQ(baseArq.startReceiveData(2), ARQ::STATUS_OK);

    // Drop the first ACK from base-station so control-node retries the same sequence.
    baseRadio.dropNextTx(1);

    ARQ::TxLinkController controlLink(controlArq, 2);
    const uint8_t payload[4] = {0xAA, 0xBB, 0xCC, 0xDD};
    ASSERT_TRUE(controlLink.submit(payload, sizeof(payload)));
    controlLink.poll(1000);

    // Base receives initial frame, delivers it, attempts ACK (dropped), and re-arms RX.
    EXPECT_EQ(baseArq.poll(), ARQ::STATUS_OK);
    ASSERT_TRUE(baseArq.available());
    ARQ::Message rxMsg;
    uint8_t rxBuf[16] = {};
    ASSERT_EQ(baseArq.readMessage(rxMsg, rxBuf, sizeof(rxBuf)), ARQ::STATUS_OK);
    EXPECT_EQ(baseArq.getRxDuplicateCount(), 0u);
    EXPECT_EQ(baseRadio.getMarcstate(), FakeRadio::kMarcRx);

    // Control times out waiting for ACK and retransmits the same sequence.
    gFakeMillis = 2200;
    ARQ::TxLinkStepResult step = controlLink.poll(2200);
    EXPECT_FALSE(step.delivered);
    EXPECT_FALSE(step.dropped);
    EXPECT_EQ(controlArq.getTxRetryCount(), 1u);

    // Base ignores duplicate payload, increments rxDuplicateCount, re-ACKs, and re-arms RX.
    EXPECT_EQ(baseArq.poll(), ARQ::STATUS_OK);
    EXPECT_FALSE(baseArq.available());
    EXPECT_EQ(baseArq.getRxDuplicateCount(), 1u);
    EXPECT_EQ(baseRadio.getMarcstate(), FakeRadio::kMarcRx);

    // Control receives the re-ACK and sleeps cleanly.
    gFakeMillis = 2250;
    step = controlLink.poll(2250);
    EXPECT_TRUE(step.delivered);
    EXPECT_EQ(controlLink.sentOk(), 1u);
    EXPECT_EQ(controlArq.getState(), ARQ::RadioState::SLEEPING);
    EXPECT_EQ(controlRadio.getMarcstate(), FakeRadio::kMarcSleep);
}

TEST(FakeRadioArq, RearmsRxAfterCorruptCrcAndRxFifoOverflow) {
    FakeRadio radio;
    ARQ::ARQ arq(radio, 2);
    ASSERT_EQ(arq.initializeCC1101(), ARQ::STATUS_OK);
    ASSERT_EQ(arq.startReceiveData(2), ARQ::STATUS_OK);
    ASSERT_EQ(radio.getMarcstate(), FakeRadio::kMarcRx);

    // Corrupt-CRC frame leaves RX -> IDLE and still asserts GDO0 (IOCFG0 == 0x01).
    uint8_t badFrame[47] = {};
    size_t badLen = 0;
    fillFrame(badFrame, &badLen, 1, ARQ::DATA_FRAME, 1, 4);
    radio.injectRxFrame(2, badFrame, sizeof(badFrame), -70, 20, false);
    EXPECT_EQ(radio.getMarcstate(), FakeRadio::kMarcIdle);

    EXPECT_EQ(arq.poll(), ARQ::STATUS_ERROR);
    EXPECT_FALSE(arq.available());
    EXPECT_EQ(radio.getMarcstate(), FakeRadio::kMarcRx);

    // Next valid frame succeeds because RX was re-armed.
    uint8_t goodFrame[47] = {};
    size_t goodLen = 0;
    fillFrame(goodFrame, &goodLen, 1, ARQ::DATA_FRAME, 2, 4);
    radio.injectRxFrame(2, goodFrame, sizeof(goodFrame), -52, 30, true);
    EXPECT_EQ(arq.poll(), ARQ::STATUS_OK);
    ASSERT_TRUE(arq.available());
    ARQ::Message msg;
    uint8_t buf[16] = {};
    ASSERT_EQ(arq.readMessage(msg, buf, sizeof(buf)), ARQ::STATUS_OK);
    EXPECT_EQ(msg.sequence, 2u);
    EXPECT_EQ(radio.getMarcstate(), FakeRadio::kMarcRx);

    // RXFIFO_OVERFLOW (0x11) surfaces via hasRxPacket(), flushes in readData(), and re-arms 0x0D.
    radio.injectRxFifoOverflow();
    EXPECT_EQ(radio.getMarcstate(), FakeRadio::kMarcRxFifoOverflow);
    EXPECT_TRUE(radio.hasRxPacket());
    EXPECT_EQ(arq.poll(), ARQ::STATUS_ERROR);
    EXPECT_FALSE(arq.available());
    EXPECT_EQ(radio.getMarcstate(), FakeRadio::kMarcRx);

    // Valid frame after overflow recovery is received cleanly.
    fillFrame(goodFrame, &goodLen, 1, ARQ::DATA_FRAME, 3, 4);
    radio.injectRxFrame(2, goodFrame, sizeof(goodFrame), -50, 34, true);
    EXPECT_EQ(arq.poll(), ARQ::STATUS_OK);
    ASSERT_TRUE(arq.available());
    ASSERT_EQ(arq.readMessage(msg, buf, sizeof(buf)), ARQ::STATUS_OK);
    EXPECT_EQ(msg.sequence, 3u);
}

TEST(FakeRadioArq, EnforcesSleepWakeAndDropsFramesOutsideRx) {
    FakeRadio radio;
    uint8_t dummyBuf[47] = {};
    size_t dummyRead = 0;

    // Uninitialized radio rejects operations and reports no RX packet.
    EXPECT_EQ(radio.startReceive(1), ARQ::RadioStatus::Error);
    EXPECT_EQ(radio.transmit(dummyBuf, sizeof(dummyBuf), 2), ARQ::RadioStatus::Error);
    EXPECT_EQ(radio.transmitWithCca(dummyBuf, sizeof(dummyBuf), 2, 3), ARQ::RadioStatus::Error);
    EXPECT_EQ(radio.readData(dummyBuf, sizeof(dummyBuf), &dummyRead), ARQ::RadioStatus::Error);
    EXPECT_FALSE(radio.hasRxPacket());

    ARQ::ARQ arq(radio, 1);
    ASSERT_EQ(arq.initializeCC1101(), ARQ::STATUS_OK);
    ASSERT_EQ(arq.sleep(), ARQ::STATUS_OK);
    EXPECT_EQ(radio.getMarcstate(), FakeRadio::kMarcSleep);

    // Sleeping FakeRadio rejects direct operations and drops injected frames.
    EXPECT_EQ(radio.startReceive(1), ARQ::RadioStatus::Error);
    EXPECT_EQ(radio.transmit(dummyBuf, sizeof(dummyBuf), 2), ARQ::RadioStatus::Error);
    EXPECT_EQ(radio.readData(dummyBuf, sizeof(dummyBuf), &dummyRead), ARQ::RadioStatus::Error);
    EXPECT_FALSE(radio.hasRxPacket());

    uint8_t frame[47] = {};
    size_t frameLen = 0;
    fillFrame(frame, &frameLen, 2, ARQ::DATA_FRAME, 10, 4);
    radio.injectRxFrame(1, frame, sizeof(frame));
    EXPECT_FALSE(radio.hasRxPacket());

    // startSendData() from SLEEP wakes the radio, transmits, and enters RX for ACK.
    const uint8_t payload[4] = {1, 2, 3, 4};
    ASSERT_EQ(arq.startSendData(payload, sizeof(payload), 2), ARQ::STATUS_OK);
    EXPECT_EQ(radio.txCount(), 1u);
    EXPECT_EQ(radio.getMarcstate(), FakeRadio::kMarcRx);

    uint8_t ackFrame[ARQ::HEADER_SIZE] = {};
    size_t ackLen = 0;
    fillFrame(ackFrame, &ackLen, 2, ARQ::ACK, 1, 0);
    radio.injectRxFrame(1, ackFrame, sizeof(ackFrame));
    EXPECT_EQ(arq.poll(1000), ARQ::STATUS_OK);
    EXPECT_EQ(radio.getMarcstate(), FakeRadio::kMarcIdle);

    // Frames injected while IDLE are silently dropped.
    radio.injectRxFrame(1, frame, sizeof(frame));
    EXPECT_FALSE(radio.hasRxPacket());

    // startReceiveData() from SLEEP wakes the radio and arms RX; wrong-address frames are dropped.
    ASSERT_EQ(arq.sleep(), ARQ::STATUS_OK);
    EXPECT_EQ(radio.getMarcstate(), FakeRadio::kMarcSleep);
    ASSERT_EQ(arq.startReceiveData(1), ARQ::STATUS_OK);
    EXPECT_EQ(radio.getMarcstate(), FakeRadio::kMarcRx);

    radio.injectRxFrame(99, frame, sizeof(frame));
    EXPECT_FALSE(radio.hasRxPacket());
    EXPECT_EQ(arq.poll(), ARQ::STATUS_BUSY);

    // CCA busy leaves FakeRadio in RX (0x0D) and returns ChannelBusy.
    radio.setCcaBusy(true);
    EXPECT_EQ(radio.transmitWithCca(frame, sizeof(frame), 2, 3), ARQ::RadioStatus::ChannelBusy);
    EXPECT_EQ(radio.getMarcstate(), FakeRadio::kMarcRx);
    radio.setCcaBusy(false);

    radio.injectRxFrame(1, frame, sizeof(frame));
    EXPECT_EQ(arq.poll(), ARQ::STATUS_OK);
    ASSERT_TRUE(arq.available());
    ARQ::Message msg;
    uint8_t rxBuf[16] = {};
    ASSERT_EQ(arq.readMessage(msg, rxBuf, sizeof(rxBuf)), ARQ::STATUS_OK);
    EXPECT_EQ(msg.sequence, 10u);
}

TEST(FakeRadioArq, EnterRxModeFailureInReceivingDoesNotLeaveStateReceivingWhileIdle) {
    // Regression test: if startReceive() fails while re-arming RX after an error, invalid
    // version, or after sending an ACK, ARQ must not stay in RadioState::RECEIVING while
    // hardware is IDLE (0x01), otherwise base-station's `getState() != RECEIVING` guard never
    // re-arms the receiver.
    FakeRadio rxErrorRadio;
    ARQ::ARQ rxErrorArq(rxErrorRadio, 2);
    ASSERT_EQ(rxErrorArq.initializeCC1101(), ARQ::STATUS_OK);
    ASSERT_EQ(rxErrorArq.startReceiveData(2), ARQ::STATUS_OK);

    uint8_t badFrame[47] = {};
    size_t badLen = 0;
    fillFrame(badFrame, &badLen, 1, ARQ::DATA_FRAME, 1, 4);
    rxErrorRadio.injectRxFrame(2, badFrame, sizeof(badFrame), -70, 20, false);
    rxErrorRadio.failNextStartReceive(1);

    EXPECT_EQ(rxErrorArq.poll(), ARQ::STATUS_ERROR);
    EXPECT_EQ(rxErrorRadio.getMarcstate(), FakeRadio::kMarcIdle);
    EXPECT_NE(rxErrorArq.getState(), ARQ::RadioState::RECEIVING);

    FakeRadio ackRearmRadio;
    ARQ::ARQ ackRearmArq(ackRearmRadio, 2);
    ASSERT_EQ(ackRearmArq.initializeCC1101(), ARQ::STATUS_OK);
    ASSERT_EQ(ackRearmArq.startReceiveData(2), ARQ::STATUS_OK);

    uint8_t goodFrame[47] = {};
    size_t goodLen = 0;
    fillFrame(goodFrame, &goodLen, 1, ARQ::DATA_FRAME, 2, 4);
    ackRearmRadio.injectRxFrame(2, goodFrame, sizeof(goodFrame), -55, 32, true);
    ackRearmRadio.failNextStartReceive(1);

    (void)ackRearmArq.poll();
    EXPECT_TRUE(ackRearmArq.available());
    EXPECT_EQ(ackRearmRadio.getMarcstate(), FakeRadio::kMarcIdle);
    EXPECT_NE(ackRearmArq.getState(), ARQ::RadioState::RECEIVING);
}

TEST(FakeRadioArq, UsesFixed8ByteAckAndRestoresDataPacketLength) {
    FakeRadio controlRadio;
    FakeRadio baseRadio;
    controlRadio.connect(&baseRadio);
    baseRadio.connect(&controlRadio);

    static uint32_t nowMs = 0;
    nowMs = 0;
    const ARQ::ARQ::ClockFn clock = [] { return nowMs; };

    ARQ::ARQ control(controlRadio, 1, clock);
    ARQ::ARQ base(baseRadio, 2, clock);
    ASSERT_EQ(control.initializeCC1101(50), ARQ::STATUS_OK);
    ASSERT_EQ(base.initializeCC1101(50), ARQ::STATUS_OK);
    ASSERT_EQ(base.startReceiveData(2), ARQ::STATUS_OK);

    // Control sends a 42-byte data frame (PKTLEN=50), then waits with PKTLEN=8.
    uint8_t payload[42] = {0xAA, 0xBB};
    ASSERT_EQ(control.startSendData(payload, sizeof(payload), 2), ARQ::STATUS_OK);
    EXPECT_EQ(control.getState(), ARQ::RadioState::WAITING_ACK);
    EXPECT_EQ(controlRadio.packetLength(), ARQ::ACK_PACKET_LENGTH);
    ASSERT_EQ(controlRadio.txCount(), 1u);
    EXPECT_EQ(controlRadio.txHistory().back().payload.size(), 49u);

    // Base receives the 50 B frame, sends a 7 B header ACK (PKTLEN=8), and restores PKTLEN=50.
    ASSERT_EQ(base.poll(), ARQ::STATUS_OK);
    EXPECT_EQ(baseRadio.packetLength(), 50u);
    EXPECT_EQ(base.getState(), ARQ::RadioState::RECEIVING);
    ASSERT_EQ(baseRadio.txCount(), 1u);
    EXPECT_EQ(baseRadio.txHistory().back().payload.size(), ARQ::HEADER_SIZE);

    // Control receives the 8 B ACK and restores PKTLEN=50.
    EXPECT_EQ(control.poll(350), ARQ::STATUS_OK);
    EXPECT_EQ(control.getState(), ARQ::RadioState::IDLE);
    EXPECT_EQ(controlRadio.packetLength(), 50u);

    // Timeout and retry path restores PKTLEN=50 for retransmit, then back to 8, then 50.
    baseRadio.dropNextTx(3);
    controlRadio.dropNextTx(3);
    ASSERT_EQ(control.startSendData(payload, sizeof(payload), 2), ARQ::STATUS_OK);
    EXPECT_EQ(controlRadio.packetLength(), ARQ::ACK_PACKET_LENGTH);

    nowMs = 350;
    EXPECT_EQ(control.poll(350), ARQ::STATUS_BUSY);
    EXPECT_EQ(controlRadio.packetLength(), ARQ::ACK_PACKET_LENGTH);
    EXPECT_EQ(controlRadio.txHistory().back().payload.size(), 49u);

    nowMs = 700;
    EXPECT_EQ(control.poll(350), ARQ::STATUS_BUSY);
    EXPECT_EQ(controlRadio.packetLength(), ARQ::ACK_PACKET_LENGTH);

    nowMs = 1050;
    EXPECT_EQ(control.poll(350), ARQ::STATUS_TIMEOUT);
    EXPECT_EQ(control.getState(), ARQ::RadioState::IDLE);
    EXPECT_EQ(controlRadio.packetLength(), 50u);
}
