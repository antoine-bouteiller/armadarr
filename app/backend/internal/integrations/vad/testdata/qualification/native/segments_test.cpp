#include "segments.hpp"

#include <initializer_list>
#include <iostream>
#include <string_view>

using silero::Interval;
using silero::Sample;

std::vector<Interval> segment(std::initializer_list<float> frames,
                              Sample length) {
  silero::Segmenter detector;
  Sample offset = 0;
  for (const float probability : frames) {
    detector.push(offset, probability);
    offset += silero::frame_size;
  }
  return detector.finish(length);
}

int main() {
  int passed = 0;
  int failed = 0;
  const auto check = [&](std::string_view name,
                         const std::vector<Interval> &actual,
                         const std::vector<Interval> &expected) {
    if (actual == expected) {
      ++passed;
      std::cout << "PASS " << name << '\n';
    } else {
      ++failed;
      std::cerr << "FAIL " << name << ": got";
      for (const auto &[start, end] : actual) {
        std::cerr << " [" << start << ", " << end << ')';
      }
      std::cerr << '\n';
    }
  };
  check("tentative end survives gray zone",
        segment({.5F, .5F, .5F, .5F, .5F, .5F, .5F, .5F, .5F, .5F, .34F, .35F,
                 .34F, .34F, .34F},
                7680),
        {{0, 5600}});
  check("renewed speech clears tentative end",
        segment({.5F, .5F, .5F, .5F, .5F, .5F, .5F, .5F, .5F, .34F, .40F, .5F,
                 .34F, .34F},
                7001),
        {{0, 7001}});
  const std::initializer_list<float> all_speech = {.5F, .5F, .5F, .5F,
                                                   .5F, .5F, .5F, .5F};
  check("discard 4000-sample EOF segment", segment(all_speech, 4000), {});
  check("keep 4001-sample EOF segment", segment(all_speech, 4001), {{0, 4001}});

  std::vector<Interval> odd_gap{{1000, 5500}, {6013, 10500}};
  silero::pad(odd_gap, 12000);
  check("odd gap leaves one uncovered sample", odd_gap,
        {{520, 5756}, {5757, 10980}});
  std::cout << passed << " passed, " << failed << " failed\n";
  return failed == 0 ? 0 : 1;
}
