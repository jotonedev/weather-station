#include <gtest/gtest.h>

#include <cstdint>

#include "SequenceGap.h"

namespace {

using sequencegap::Tracker;

TEST(SequenceGap, ContiguousSequencesMissNothing) {
    Tracker tracker;
    EXPECT_EQ(tracker.observe(1), 0);
    EXPECT_EQ(tracker.observe(2), 0);
    EXPECT_EQ(tracker.observe(3), 0);
}

TEST(SequenceGap, SingleDuplicateFrameMissesNothing) {
    Tracker tracker;
    tracker.observe(10);
    EXPECT_EQ(tracker.observe(10), 0);
    EXPECT_EQ(tracker.observe(11), 0);
}

TEST(SequenceGap, ForwardGapCountsDroppedFrames) {
    Tracker tracker;
    tracker.observe(100);
    EXPECT_EQ(tracker.observe(105), 4);
    EXPECT_EQ(tracker.observe(106), 0);
}

TEST(SequenceGap, ZeroBaselineCountsGapFromZero) {
    Tracker tracker;
    EXPECT_EQ(tracker.observe(0), 0);
    EXPECT_EQ(tracker.observe(3), 2);
}

TEST(SequenceGap, MaxCountedForwardGap) {
    Tracker tracker;
    tracker.observe(1);
    EXPECT_EQ(tracker.observe(0x8000), 0x7FFE);
}

TEST(SequenceGap, ExactRolloverResetsBaseline) {
    Tracker tracker;
    tracker.observe(0xFFFF);
    EXPECT_EQ(tracker.observe(0), 0);
    EXPECT_EQ(tracker.observe(1), 0);
}

TEST(SequenceGap, ForwardGapOfHalfRangeResetsBaseline) {
    Tracker tracker;
    tracker.observe(100);
    EXPECT_EQ(tracker.observe(100 + 0x8000), 0);
    EXPECT_EQ(tracker.observe(100 + 0x8000 + 3), 2);
}

TEST(SequenceGap, BackwardJumpIsPeerRestartAndResets) {
    Tracker tracker;
    // Control-node reboots reset the sequence counter, so a drop from a high
    // baseline to a low sequence must not count thousands of phantom frames.
    tracker.observe(60000);
    EXPECT_EQ(tracker.observe(1), 0);
    EXPECT_EQ(tracker.observe(4), 2);
}

} // namespace
