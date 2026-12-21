#include <gtest/gtest.h>

#include <cstdint>
#include <limits>

#include "Ingest.h"

namespace {

// A reading with every measurement and diagnostic marked absent.
WeatherData sentinelReading() {
    WeatherData data = {};
    data.windData.windSpeed = weather::kInvalidUint16;
    data.windData.windGust = weather::kInvalidUint16;
    data.windData.windAngle = weather::kInvalidUint16;
    data.windData.anemometerMagnetStatus.status = weather::kInvalidMagnetStatus;
    data.windData.windVaneMagnetStatus.status = weather::kInvalidMagnetStatus;
    data.airData.temperature = weather::kInvalidTemperature;
    data.airData.humidity = weather::kInvalidUint16;
    data.airData.pressure = weather::kInvalidUint16;
    data.rainData.rainfall_1h = weather::kInvalidUint16;
    data.rainData.rainfall_24h = weather::kInvalidUint16;
    data.rainData.rainRate = weather::kInvalidUint16;
    data.rainData.magnetStatus.status = weather::kInvalidMagnetStatus;
    data.airQualityData.pm1_0 = weather::kInvalidUint16;
    data.airQualityData.pm2_5 = weather::kInvalidUint16;
    data.airQualityData.pm10_0 = weather::kInvalidUint16;
    // No valid ACK yet, so the ack link fields are omitted from payloads.
    data.health.lastAckLqi = weather::kInvalidLqi;
    return data;
}

} // namespace

TEST(Ingest, FormatFloatTrimsZeros) {
    char out[32];
    EXPECT_EQ(formatFloat(out, sizeof(out), 21.50f), 4);
    EXPECT_STREQ(out, "21.5");

    EXPECT_EQ(formatFloat(out, sizeof(out), 10.00f), 2);
    EXPECT_STREQ(out, "10");

    EXPECT_EQ(formatFloat(out, sizeof(out), 0.0f), 1);
    EXPECT_STREQ(out, "0");

    EXPECT_EQ(formatFloat(out, sizeof(out), 0.05f), 4);
    EXPECT_STREQ(out, "0.05");

    EXPECT_EQ(formatFloat(out, sizeof(out), 0.10f), 3);
    EXPECT_STREQ(out, "0.1");
}

TEST(Ingest, FormatFloatRejectsNonFinite) {
    char out[32];
    EXPECT_EQ(formatFloat(out, sizeof(out), std::numeric_limits<float>::quiet_NaN()), 0);
    EXPECT_EQ(formatFloat(out, sizeof(out), std::numeric_limits<float>::infinity()), 0);
    EXPECT_EQ(formatFloat(out, sizeof(out), -std::numeric_limits<float>::infinity()), 0);
}

TEST(Ingest, FormatFloatNegativeNearZeroAndBufferBounds) {
    char out[32];
    EXPECT_EQ(formatFloat(out, sizeof(out), -3.2f), 4);
    EXPECT_STREQ(out, "-3.2");

    EXPECT_EQ(formatFloat(out, sizeof(out), -10.0f), 3);
    EXPECT_STREQ(out, "-10");

    EXPECT_EQ(formatFloat(out, sizeof(out), -0.0f), 1);
    EXPECT_STREQ(out, "0");

    EXPECT_EQ(formatFloat(out, sizeof(out), 0.001f), 1);
    EXPECT_STREQ(out, "0");

    EXPECT_EQ(formatFloat(out, sizeof(out), -0.001f), 1);
    EXPECT_STREQ(out, "0");

    EXPECT_EQ(formatFloat(out, 0, 1.0f), 0);
    EXPECT_EQ(formatFloat(nullptr, 8, 1.0f), 0);

    char buf5[5];
    char buf6[6];
    EXPECT_EQ(formatFloat(buf5, sizeof(buf5), 21.50f), 0);
    EXPECT_EQ(formatFloat(buf6, sizeof(buf6), 21.50f), 4);
    EXPECT_STREQ(buf6, "21.5");

    EXPECT_EQ(formatFloat(buf5, sizeof(buf5), 12.34f), 0);
    EXPECT_EQ(formatFloat(buf6, sizeof(buf6), 12.34f), 5);
    EXPECT_STREQ(buf6, "12.34");
}

TEST(Ingest, FormatIso8601) {
    char out[32];
    EXPECT_EQ(formatIso8601(0, out, sizeof(out)), 20);
    EXPECT_STREQ(out, "1970-01-01T00:00:00Z");

    EXPECT_EQ(formatIso8601(1700000000, out, sizeof(out)), 20);
    EXPECT_STREQ(out, "2023-11-14T22:13:20Z");
}

TEST(Ingest, FormatIso8601RejectsSmallBuffer) {
    char exactFail[20];
    EXPECT_EQ(formatIso8601(1700000000, exactFail, sizeof(exactFail)), 0);
    EXPECT_EQ(formatIso8601(1700000000, nullptr, 21), 0);

    char exactOk[21];
    EXPECT_EQ(formatIso8601(1700000000, exactOk, sizeof(exactOk)), 20);
    EXPECT_STREQ(exactOk, "2023-11-14T22:13:20Z");
}

TEST(Ingest, SanitizeNodeId) {
    char out[32];
    EXPECT_TRUE(sanitizeNodeId("Weather Mast #1", out, sizeof(out)));
    EXPECT_STREQ(out, "WeatherMast1");

    EXPECT_TRUE(sanitizeNodeId("a/b c", out, sizeof(out)));
    EXPECT_STREQ(out, "abc");

    EXPECT_FALSE(sanitizeNodeId("!!!", out, sizeof(out)));
}

TEST(Ingest, SanitizeNodeIdEdgeCases) {
    char out[32];
    EXPECT_FALSE(sanitizeNodeId(nullptr, out, sizeof(out)));
    EXPECT_FALSE(sanitizeNodeId("n1", nullptr, 8));
    EXPECT_FALSE(sanitizeNodeId("n1", out, 0));
    EXPECT_FALSE(sanitizeNodeId("n1", out, 1));
    EXPECT_FALSE(sanitizeNodeId("", out, sizeof(out)));
    EXPECT_FALSE(sanitizeNodeId(" \t\n!@# ", out, sizeof(out)));

    char small[5];
    EXPECT_TRUE(sanitizeNodeId("  ab-cdef", small, sizeof(small)));
    EXPECT_STREQ(small, "ab-c");
}

TEST(Ingest, SinglePayloadFullFields) {
    WeatherData data = {};
    data.windData.windSpeed = weather::encodeWindSpeed(4.8f);
    data.windData.windGust = weather::encodeWindSpeed(8.4f);
    data.windData.windAngle = weather::encodeWindAngle(180.0f);
    data.windData.anemometerMagnetStatus.status = 32;
    data.windData.anemometerMagnetStatus.agc = 128;
    data.windData.anemometerMagnetStatus.agcVariance = 2;
    data.windData.windVaneMagnetStatus.status = weather::kInvalidMagnetStatus;
    data.airData.temperature = weather::encodeTemperature(21.5f);
    data.airData.humidity = weather::encodeHumidity(55.2f);
    data.airData.pressure = weather::encodePressure(1013.5f);
    data.rainData.rainfall_1h = 25;
    data.rainData.rainfall_24h = 321;
    data.rainData.rainRate = 120;
    data.rainData.magnetStatus.status = 32;
    data.rainData.magnetStatus.agc = 130;
    data.rainData.magnetStatus.agcVariance = 0;
    data.airQualityData.pm1_0 = 8;
    data.airQualityData.pm2_5 = 14;
    data.airQualityData.pm10_0 = 22;
    data.health.lastAckLqi = weather::kInvalidLqi;

    IngestReading const reading = {.data = data, .epoch = 1700000000u, .rxRssi = -67, .rxLqi = 81};

    char payload[1024];
    int const len = buildSinglePayload(reading, "weather-mast", payload, sizeof(payload), 0.0f);
    ASSERT_GT(len, 0);
    EXPECT_STREQ(payload,
                 "{\"node_id\":\"weather-mast\",\"timestamp\":\"2023-11-14T22:13:20Z\","
                 "\"wind_speed\":4.8,\"wind_gust\":8.4,\"wind_angle\":180,\"raw_wind_angle\":180,"
                 "\"anemo_status\":32,\"anemo_agc\":128,\"anemo_agc_variance\":2,"
                 "\"temperature\":21.5,\"humidity\":55.2,\"pressure\":1013.5,\"rain_1h\":0.25,"
                 "\"rain_24h\":3.21,\"rain_rate\":12,\"rain_status\":32,\"rain_agc\":130,"
                 "\"rain_agc_variance\":0,\"pm1_0\":8,\"pm2_5\":14,\"pm10_0\":22,"
                 "\"aht_ok\":false,\"bmp_ok\":false,\"rain_calibrated\":false,"
                 "\"rain_jammed\":false,\"pms_timeout\":false,\"pms_error\":false,"
                 "\"pm_fault\":false,\"reset_reason\":0,\"boot_count\":0,"
                 "\"rx_rssi\":-67,\"rx_lqi\":81,\"buffer_dropped\":0}");
}

TEST(Ingest, SinglePayloadOmitsAbsentSensorFieldsAndTimestampWhenNoEpoch) {
    IngestReading const reading = {.data = sentinelReading(), .epoch = 0};

    char payload[512];
    int const len = buildSinglePayload(reading, "weather-mast", payload, sizeof(payload), 0.0f);
    ASSERT_GT(len, 0);
    EXPECT_STREQ(payload, "{\"node_id\":\"weather-mast\","
                          "\"aht_ok\":false,\"bmp_ok\":false,\"rain_calibrated\":false,"
                          "\"rain_jammed\":false,\"pms_timeout\":false,\"pms_error\":false,"
                          "\"pm_fault\":false,\"reset_reason\":0,\"boot_count\":0,"
                          "\"buffer_dropped\":0}");
}

// long is 32-bit on ESP32, so buffer_dropped must serialize as unsigned.
// Values at or above 2^31 must never wrap negative.
TEST(Ingest, SinglePayloadSerializesBufferDroppedAboveInt32Range) {
    IngestReading const reading = {.data = sentinelReading(), .bufferDropped = 3000000000u};

    char payload[512];
    int const len = buildSinglePayload(reading, "n1", payload, sizeof(payload), 0.0f);
    ASSERT_GT(len, 0);
    EXPECT_STREQ(payload, "{\"node_id\":\"n1\","
                          "\"aht_ok\":false,\"bmp_ok\":false,\"rain_calibrated\":false,"
                          "\"rain_jammed\":false,\"pms_timeout\":false,\"pms_error\":false,"
                          "\"pm_fault\":false,\"reset_reason\":0,\"boot_count\":0,"
                          "\"buffer_dropped\":3000000000}");
}

TEST(Ingest, SinglePayloadSerializesWindVaneMagnetStatus) {
    WeatherData data = sentinelReading();
    data.windData.windVaneMagnetStatus = {.status = 32, .agc = 110, .agcVariance = 5};
    IngestReading const reading = {.data = data, .epoch = 0};

    char payload[512];
    int const len = buildSinglePayload(reading, "n1", payload, sizeof(payload), 0.0f);
    ASSERT_GT(len, 0);
    EXPECT_STREQ(payload, "{\"node_id\":\"n1\",\"vane_status\":32,\"vane_agc\":110,"
                          "\"vane_agc_variance\":5,"
                          "\"aht_ok\":false,\"bmp_ok\":false,\"rain_calibrated\":false,"
                          "\"rain_jammed\":false,\"pms_timeout\":false,\"pms_error\":false,"
                          "\"pm_fault\":false,\"reset_reason\":0,\"boot_count\":0,"
                          "\"buffer_dropped\":0}");
}

TEST(Ingest, BatchPayload) {
    IngestReading readings[2] = {
        {.data = sentinelReading(), .epoch = 0},
        {.data = sentinelReading(), .epoch = 1},
    };

    char payload[512];
    int const len = buildBatchPayload(readings, 2, "n1", payload, sizeof(payload), 0.0f);
    ASSERT_GT(len, 0);
    EXPECT_STREQ(payload, "[{\"node_id\":\"n1\","
                          "\"aht_ok\":false,\"bmp_ok\":false,\"rain_calibrated\":false,"
                          "\"rain_jammed\":false,\"pms_timeout\":false,\"pms_error\":false,"
                          "\"pm_fault\":false,\"reset_reason\":0,\"boot_count\":0,"
                          "\"buffer_dropped\":0},{\"node_id\":\"n1\","
                          "\"timestamp\":\"1970-01-01T00:00:01Z\","
                          "\"aht_ok\":false,\"bmp_ok\":false,\"rain_calibrated\":false,"
                          "\"rain_jammed\":false,\"pms_timeout\":false,\"pms_error\":false,"
                          "\"pm_fault\":false,\"reset_reason\":0,\"boot_count\":0,"
                          "\"buffer_dropped\":0}]");
}

TEST(Ingest, BatchPayloadSerializesHealthAndLinkFields) {
    WeatherData data = sentinelReading();
    data.airData.temperature = weather::encodeTemperature(19.0f);
    data.health.flags = 0x7F;
    data.health.resetReason = 5;
    data.health.bootCount = 12;
    data.health.lastAckRssi = -45;
    data.health.lastAckLqi = 200;

    // The second reading has no valid ACK yet, so ack_rssi and ack_lqi are
    // omitted while the other health fields still serialize.
    IngestReading const readings[2] = {
        {.data = data, .epoch = 1700000000u, .rxRssi = -62, .rxLqi = 77, .bufferDropped = 3},
        {.data = sentinelReading(), .epoch = 0, .rxRssi = -61, .rxLqi = 78, .bufferDropped = 4},
    };

    char payload[1024];
    int const len = buildBatchPayload(readings, 2, "weather-mast", payload, sizeof(payload), 0.0f);
    ASSERT_GT(len, 0);
    EXPECT_STREQ(payload, "[{\"node_id\":\"weather-mast\","
                          "\"timestamp\":\"2023-11-14T22:13:20Z\",\"temperature\":19,"
                          "\"aht_ok\":true,\"bmp_ok\":true,\"rain_calibrated\":true,"
                          "\"rain_jammed\":true,\"pms_timeout\":true,\"pms_error\":true,"
                          "\"pm_fault\":true,\"reset_reason\":5,\"boot_count\":12,"
                          "\"ack_rssi\":-45,\"ack_lqi\":200,\"rx_rssi\":-62,\"rx_lqi\":77,"
                          "\"buffer_dropped\":3},{\"node_id\":\"weather-mast\","
                          "\"aht_ok\":false,\"bmp_ok\":false,\"rain_calibrated\":false,"
                          "\"rain_jammed\":false,\"pms_timeout\":false,\"pms_error\":false,"
                          "\"pm_fault\":false,\"reset_reason\":0,\"boot_count\":0,"
                          "\"rx_rssi\":-61,\"rx_lqi\":78,\"buffer_dropped\":4}]");
}

TEST(Ingest, BatchRejectsEmpty) {
    IngestReading const readings[1] = {{.data = sentinelReading(), .epoch = 0}};
    char payload[64];
    EXPECT_EQ(buildBatchPayload(nullptr, 1, "n1", payload, sizeof(payload), 0.0f), 0);
    EXPECT_EQ(buildBatchPayload(readings, 0, "n1", payload, sizeof(payload), 0.0f), 0);
    EXPECT_EQ(buildBatchPayload(readings, 1, "n1", nullptr, sizeof(payload), 0.0f), 0);
    EXPECT_EQ(buildBatchPayload(readings, 1, "n1", payload, 0, 0.0f), 0);
    EXPECT_EQ(buildBatchPayload(readings, 1, nullptr, payload, sizeof(payload), 0.0f), 0);
    EXPECT_EQ(buildSinglePayload(readings[0], nullptr, payload, sizeof(payload), 0.0f), 0);
}

TEST(Ingest, BatchRejectsMidBatchOverflow) {
    IngestReading const readings[2] = {
        {.data = sentinelReading(), .epoch = 0},
        {.data = sentinelReading(), .epoch = 0},
    };
    constexpr char kExpected[] =
        R"([{"node_id":"n1","aht_ok":false,"bmp_ok":false,"rain_calibrated":false,"rain_jammed":false,"pms_timeout":false,"pms_error":false,"pm_fault":false,"reset_reason":0,"boot_count":0,"buffer_dropped":0},{"node_id":"n1","aht_ok":false,"bmp_ok":false,"rain_calibrated":false,"rain_jammed":false,"pms_timeout":false,"pms_error":false,"pm_fault":false,"reset_reason":0,"boot_count":0,"buffer_dropped":0}])";
    constexpr size_t kExactLen = sizeof(kExpected) - 1;
    char buf20[20];
    char buf35[35];
    char tooSmall[kExactLen];
    char exactFit[kExactLen + 1];

    EXPECT_EQ(buildBatchPayload(readings, 2, "n1", buf20, sizeof(buf20), 0.0f), 0);
    EXPECT_EQ(buildBatchPayload(readings, 2, "n1", buf35, sizeof(buf35), 0.0f), 0);
    EXPECT_EQ(buildBatchPayload(readings, 2, "n1", tooSmall, sizeof(tooSmall), 0.0f), 0);
    EXPECT_EQ(buildBatchPayload(readings, 2, "n1", exactFit, sizeof(exactFit), 0.0f),
              static_cast<int>(kExactLen));
    EXPECT_STREQ(exactFit, kExpected);
}

TEST(Ingest, BackoffDelays) {
    BackoffPolicy policy;
    policy.minDelayMs = 1000;
    policy.maxDelayMs = 60000;
    policy.multiplier = 2;
    policy.maxAttempts = 0;

    EXPECT_EQ(backoffDelayMs(policy, 0), 0);
    EXPECT_EQ(backoffDelayMs(policy, 1), 1000);
    EXPECT_EQ(backoffDelayMs(policy, 2), 2000);
    EXPECT_EQ(backoffDelayMs(policy, 3), 4000);
    EXPECT_EQ(backoffDelayMs(policy, 7), 60000);
}

TEST(Ingest, BackoffDelayEdgeCases) {
    BackoffPolicy zeroMult;
    zeroMult.minDelayMs = 1000;
    zeroMult.maxDelayMs = 60000;
    zeroMult.multiplier = 0;
    EXPECT_EQ(backoffDelayMs(zeroMult, 0), 0u);
    EXPECT_EQ(backoffDelayMs(zeroMult, 1), 1000u);
    EXPECT_EQ(backoffDelayMs(zeroMult, 2), 0u);
    EXPECT_EQ(backoffDelayMs(zeroMult, 3), 0u);

    BackoffPolicy invertedBounds;
    invertedBounds.minDelayMs = 5000;
    invertedBounds.maxDelayMs = 1000;
    invertedBounds.multiplier = 2;
    EXPECT_EQ(backoffDelayMs(invertedBounds, 0), 0u);
    EXPECT_EQ(backoffDelayMs(invertedBounds, 1), 1000u);
    EXPECT_EQ(backoffDelayMs(invertedBounds, 2), 1000u);

    BackoffPolicy standard;
    standard.minDelayMs = 1000;
    standard.maxDelayMs = 60000;
    standard.multiplier = 2;
    EXPECT_EQ(backoffDelayMs(standard, 255), 60000u);

    BackoffPolicy largeMult;
    largeMult.minDelayMs = std::numeric_limits<uint32_t>::max() - 1;
    largeMult.maxDelayMs = std::numeric_limits<uint32_t>::max();
    largeMult.multiplier = std::numeric_limits<uint32_t>::max();
    EXPECT_EQ(backoffDelayMs(largeMult, 1), std::numeric_limits<uint32_t>::max() - 1);
    EXPECT_EQ(backoffDelayMs(largeMult, 2), std::numeric_limits<uint32_t>::max());
}

TEST(Ingest, BackoffRetryLimit) {
    BackoffPolicy policy;
    policy.maxAttempts = 3;
    EXPECT_TRUE(shouldRetry(policy, 0));
    EXPECT_TRUE(shouldRetry(policy, 1));
    EXPECT_TRUE(shouldRetry(policy, 2));
    EXPECT_FALSE(shouldRetry(policy, 3));

    policy.maxAttempts = 0;
    EXPECT_TRUE(shouldRetry(policy, 99));
}

TEST(Ingest, SinglePayloadRejectsSmallBuffer) {
    WeatherData data = sentinelReading();
    data.airData.temperature = weather::encodeTemperature(18.4f);
    IngestReading const reading = {.data = data, .epoch = 1};
    char payload[16];
    EXPECT_EQ(buildSinglePayload(reading, "n1", payload, sizeof(payload), 0.0f), 0);
}

TEST(Ingest, SinglePayloadMagnetStatusVariants) {
    // MD=0 (0x00), ML (0x30), MH (0x28) emit all 3 magnet fields.
    WeatherData data = sentinelReading();
    data.windData.anemometerMagnetStatus = {.status = 0x00, .agc = 100, .agcVariance = 3};
    data.windData.windVaneMagnetStatus = {.status = 0x30, .agc = 110, .agcVariance = 4};
    data.rainData.magnetStatus = {.status = 0x28, .agc = 120, .agcVariance = 5};
    IngestReading const readingAll = {.data = data, .epoch = 0};

    char payload[512];
    int len = buildSinglePayload(readingAll, "n1", payload, sizeof(payload), 0.0f);
    ASSERT_GT(len, 0);
    EXPECT_STREQ(payload, "{\"node_id\":\"n1\",\"anemo_status\":0,\"anemo_agc\":100,"
                          "\"anemo_agc_variance\":3,\"vane_status\":48,\"vane_agc\":110,"
                          "\"vane_agc_variance\":4,\"rain_status\":40,\"rain_agc\":120,"
                          "\"rain_agc_variance\":5,"
                          "\"aht_ok\":false,\"bmp_ok\":false,\"rain_calibrated\":false,"
                          "\"rain_jammed\":false,\"pms_timeout\":false,\"pms_error\":false,"
                          "\"pm_fault\":false,\"reset_reason\":0,\"boot_count\":0,"
                          "\"buffer_dropped\":0}");

    // I2C error (0x80) emits only *_status: 128 without *_agc or *_agc_variance,
    // and 0xFF omits all 3.
    WeatherData errData = sentinelReading();
    errData.windData.anemometerMagnetStatus = {
        .status = weather::kMagnetStatusI2cError,
        .agc = 99,
        .agcVariance = 7,
    };
    errData.windData.windVaneMagnetStatus = {
        .status = weather::kInvalidMagnetStatus,
        .agc = 88,
        .agcVariance = 6,
    };
    IngestReading const readingErr = {.data = errData, .epoch = 0};

    len = buildSinglePayload(readingErr, "n1", payload, sizeof(payload), 0.0f);
    ASSERT_GT(len, 0);
    EXPECT_STREQ(payload, "{\"node_id\":\"n1\",\"anemo_status\":128,"
                          "\"aht_ok\":false,\"bmp_ok\":false,\"rain_calibrated\":false,"
                          "\"rain_jammed\":false,\"pms_timeout\":false,\"pms_error\":false,"
                          "\"pm_fault\":false,\"reset_reason\":0,\"boot_count\":0,"
                          "\"buffer_dropped\":0}");
}

TEST(Ingest, IsTransientHttpStatus) {
    EXPECT_TRUE(isTransientHttpStatus(-1));
    EXPECT_TRUE(isTransientHttpStatus(-11));
    EXPECT_TRUE(isTransientHttpStatus(408));
    EXPECT_TRUE(isTransientHttpStatus(429));
    EXPECT_TRUE(isTransientHttpStatus(500));
    EXPECT_TRUE(isTransientHttpStatus(502));
    EXPECT_TRUE(isTransientHttpStatus(503));

    EXPECT_FALSE(isTransientHttpStatus(200));
    EXPECT_FALSE(isTransientHttpStatus(204));
    EXPECT_FALSE(isTransientHttpStatus(400));
    EXPECT_FALSE(isTransientHttpStatus(401));
    EXPECT_FALSE(isTransientHttpStatus(404));
    EXPECT_FALSE(isTransientHttpStatus(422));
}

TEST(Ingest, ApplyWindAngleOffset) {
    EXPECT_FLOAT_EQ(applyWindAngleOffset(97.0f, 0.0f), 97.0f);
    EXPECT_FLOAT_EQ(applyWindAngleOffset(97.0f, 243.0f), 340.0f);
    EXPECT_FLOAT_EQ(applyWindAngleOffset(97.0f, -117.0f), 340.0f);
    EXPECT_FLOAT_EQ(applyWindAngleOffset(350.0f, 20.0f), 10.0f);
    EXPECT_FLOAT_EQ(applyWindAngleOffset(180.0f, 180.0f), 0.0f);
    EXPECT_FLOAT_EQ(applyWindAngleOffset(45.0f, 720.0f), 45.0f);
    EXPECT_FLOAT_EQ(applyWindAngleOffset(45.0f, -720.0f), 45.0f);
    EXPECT_FLOAT_EQ(applyWindAngleOffset(97.0f, std::numeric_limits<float>::quiet_NaN()), 97.0f);
    EXPECT_FLOAT_EQ(applyWindAngleOffset(97.0f, std::numeric_limits<float>::infinity()), 97.0f);
}

TEST(Ingest, WindAngleOffsetInPayloads) {
    WeatherData valid = sentinelReading();
    valid.windData.windAngle = weather::encodeWindAngle(97.0f);

    IngestReading const readings[2] = {
        {.data = valid, .epoch = 0},
        {.data = sentinelReading(), .epoch = 0},
    };

    char singlePayload[512];
    int const singleLen =
        buildSinglePayload(readings[0], "n1", singlePayload, sizeof(singlePayload), 243.0f);
    ASSERT_GT(singleLen, 0);
    EXPECT_STREQ(singlePayload, "{\"node_id\":\"n1\",\"wind_angle\":340,\"raw_wind_angle\":97,"
                                "\"aht_ok\":false,\"bmp_ok\":false,\"rain_calibrated\":false,"
                                "\"rain_jammed\":false,\"pms_timeout\":false,\"pms_error\":false,"
                                "\"pm_fault\":false,\"reset_reason\":0,\"boot_count\":0,"
                                "\"buffer_dropped\":0}");

    char batchPayload[1024];
    int const batchLen =
        buildBatchPayload(readings, 2, "n1", batchPayload, sizeof(batchPayload), 243.0f);
    ASSERT_GT(batchLen, 0);
    EXPECT_STREQ(batchPayload, "[{\"node_id\":\"n1\",\"wind_angle\":340,\"raw_wind_angle\":97,"
                               "\"aht_ok\":false,\"bmp_ok\":false,\"rain_calibrated\":false,"
                               "\"rain_jammed\":false,\"pms_timeout\":false,\"pms_error\":false,"
                               "\"pm_fault\":false,\"reset_reason\":0,\"boot_count\":0,"
                               "\"buffer_dropped\":0},{\"node_id\":\"n1\","
                               "\"aht_ok\":false,\"bmp_ok\":false,\"rain_calibrated\":false,"
                               "\"rain_jammed\":false,\"pms_timeout\":false,\"pms_error\":false,"
                               "\"pm_fault\":false,\"reset_reason\":0,\"boot_count\":0,"
                               "\"buffer_dropped\":0}]");
}
