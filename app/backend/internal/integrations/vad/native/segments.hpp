#pragma once

#include <algorithm>
#include <array>
#include <cstddef>
#include <cstdint>
#include <optional>
#include <utility>
#include <vector>

namespace silero {
using Sample = std::int64_t;
using Interval = std::array<Sample, 2>;

constexpr int sample_rate = 16000;
constexpr int frame_size = 512;

inline void pad(std::vector<Interval> &intervals, Sample length) {
  constexpr Sample padding = sample_rate * 30 / 1000;
  if (intervals.empty()) {
    return;
  }
  intervals.front()[0] = std::max<Sample>(0, intervals.front()[0] - padding);
  for (std::size_t i = 1; i < intervals.size(); ++i) {
    auto &end = intervals[i - 1][1];
    auto &start = intervals[i][0];
    const Sample extension = std::min(padding, (start - end) / 2);
    end += extension;
    start -= extension;
  }
  intervals.back()[1] = std::min(length, intervals.back()[1] + padding);
}

class Segmenter {
public:
  void push(Sample offset, float probability) {
    if (probability >= 0.50F) {
      tentative_end_.reset();
      if (!start_) {
        start_ = offset;
      }
    } else if (probability < 0.35F && start_) {
      if (!tentative_end_) {
        tentative_end_ = offset;
      }
      if (offset - *tentative_end_ >= sample_rate / 10) {
        close(*tentative_end_);
        tentative_end_.reset();
      }
    }
  }

  std::vector<Interval> finish(Sample length) {
    if (start_) {
      close(length);
    }
    pad(intervals_, length);
    return std::move(intervals_);
  }

private:
  void close(Sample end) {
    if (end - *start_ > sample_rate / 4) {
      intervals_.push_back({*start_, end});
    }
    start_.reset();
  }

  std::optional<Sample> start_, tentative_end_;
  std::vector<Interval> intervals_;
};
} // namespace silero
