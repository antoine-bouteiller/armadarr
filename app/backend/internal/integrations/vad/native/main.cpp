#include "segments.hpp"

#include <onnxruntime_cxx_api.h>

#include <algorithm>
#include <array>
#include <cmath>
#include <cstdint>
#include <cstring>
#include <fstream>
#include <iostream>
#include <stdexcept>
#include <string>
#include <string_view>
#include <vector>

namespace {
using silero::frame_size;
using silero::Interval;
using silero::Sample;
using silero::sample_rate;

constexpr int context_size = 64;
constexpr int state_size = 2 * 128;

unsigned le16(const unsigned char *bytes) {
  return static_cast<unsigned>(bytes[0]) |
         (static_cast<unsigned>(bytes[1]) << 8);
}

std::uint32_t le32(const unsigned char *bytes) {
  return le16(bytes) | (static_cast<std::uint32_t>(le16(bytes + 2)) << 16);
}

class Wave {
public:
  explicit Wave(const char *path) : input_(path, std::ios::binary) {
    if (!input_) {
      throw std::runtime_error("could not open WAV");
    }
    input_.seekg(0, std::ios::end);
    const auto file_end = input_.tellg();
    input_.seekg(0);
    std::array<unsigned char, 12> header{};
    read(header.data(), header.size());
    const auto riff_end = static_cast<Sample>(le32(header.data() + 4)) + 8;
    if (std::memcmp(header.data(), "RIFF", 4) != 0 ||
        std::memcmp(header.data() + 8, "WAVE", 4) != 0 || riff_end < 12 ||
        riff_end > file_end) {
      throw std::runtime_error("invalid RIFF/WAVE header");
    }

    bool has_format = false;
    Sample data_offset = 0;
    for (Sample offset = 12; offset < riff_end;) {
      std::array<unsigned char, 8> chunk{};
      if (riff_end - offset < static_cast<Sample>(chunk.size())) {
        throw std::runtime_error("truncated WAV chunk header");
      }
      input_.seekg(offset);
      read(chunk.data(), chunk.size());
      offset += chunk.size();
      const Sample size = le32(chunk.data() + 4);
      const Sample next = offset + size + size % 2;
      if (next > riff_end) {
        throw std::runtime_error("truncated WAV chunk");
      }

      if (std::memcmp(chunk.data(), "fmt ", 4) == 0) {
        std::array<unsigned char, 16> format{};
        if (has_format || size < static_cast<Sample>(format.size())) {
          throw std::runtime_error("invalid WAV format chunk");
        }
        read(format.data(), format.size());
        if (le16(format.data()) != 1 || le16(format.data() + 2) != 1 ||
            le32(format.data() + 4) != sample_rate ||
            le32(format.data() + 8) != sample_rate * 2 ||
            le16(format.data() + 12) != 2 || le16(format.data() + 14) != 16) {
          throw std::runtime_error("expected mono 16 kHz signed 16-bit PCM");
        }
        has_format = true;
      } else if (std::memcmp(chunk.data(), "data", 4) == 0) {
        if (data_offset != 0 || size % 2 != 0) {
          throw std::runtime_error("invalid WAV data chunk");
        }
        data_offset = offset;
        length_ = size / 2;
      }
      offset = next;
    }
    if (!has_format || data_offset == 0) {
      throw std::runtime_error("missing WAV format or data chunk");
    }
    input_.seekg(data_offset);
  }

  Sample length() const { return length_; }

  void read_frame(float *samples, Sample count) {
    std::array<unsigned char, frame_size * 2> bytes;
    read(bytes.data(), count * 2);
    for (Sample i = 0; i < count; ++i) {
      const int raw = le16(bytes.data() + i * 2);
      samples[i] = static_cast<float>(raw < 32768 ? raw : raw - 65536) / 32768;
    }
    std::fill(samples + count, samples + frame_size, 0.0F);
  }

private:
  void read(unsigned char *out, std::streamsize size) {
    if (!input_.read(reinterpret_cast<char *>(out), size)) {
      throw std::runtime_error("could not read WAV");
    }
  }

  std::ifstream input_;
  Sample length_ = 0;
};

std::vector<Interval> detect(Ort::Session &session, const char *path) {
  Wave wave(path);
  silero::Segmenter segmenter;
  // Both the recurrent state and the audio context start from zero per WAV.
  std::array<float, state_size> state{};
  std::array<float, context_size + frame_size> frame{};
  std::int64_t rate = sample_rate;
  constexpr std::array<std::int64_t, 2> frame_shape{1,
                                                    context_size + frame_size};
  constexpr std::array<std::int64_t, 3> state_shape{2, 1, 128};
  const auto memory =
      Ort::MemoryInfo::CreateCpu(OrtArenaAllocator, OrtMemTypeDefault);
  const std::array<Ort::Value, 3> inputs{
      Ort::Value::CreateTensor<float>(memory, frame.data(), frame.size(),
                                      frame_shape.data(), frame_shape.size()),
      Ort::Value::CreateTensor<float>(memory, state.data(), state.size(),
                                      state_shape.data(), state_shape.size()),
      Ort::Value::CreateTensor<std::int64_t>(memory, &rate, 1, nullptr, 0),
  };
  constexpr const char *input_names[] = {"input", "state", "sr"};
  constexpr const char *output_names[] = {"output", "stateN"};
  const Ort::RunOptions run_options;

  for (Sample offset = 0; offset < wave.length(); offset += frame_size) {
    wave.read_frame(frame.data() + context_size,
                    std::min<Sample>(frame_size, wave.length() - offset));
    const auto outputs = session.Run(run_options, input_names, inputs.data(),
                                     inputs.size(), output_names, 2);
    const auto probability_info = outputs[0].GetTensorTypeAndShapeInfo();
    const auto state_info = outputs[1].GetTensorTypeAndShapeInfo();
    if (probability_info.GetElementType() !=
            ONNX_TENSOR_ELEMENT_DATA_TYPE_FLOAT ||
        probability_info.GetElementCount() != 1 ||
        state_info.GetElementType() != ONNX_TENSOR_ELEMENT_DATA_TYPE_FLOAT ||
        state_info.GetElementCount() != state.size()) {
      throw std::runtime_error("unexpected Silero output tensors");
    }
    const float probability = *outputs[0].GetTensorData<float>();
    if (!std::isfinite(probability) || probability < 0.0F ||
        probability > 1.0F) {
      throw std::runtime_error("invalid Silero probability");
    }
    segmenter.push(offset, probability);
    std::copy_n(outputs[1].GetTensorData<float>(), state.size(), state.begin());
    std::copy_n(frame.end() - context_size, context_size, frame.begin());
  }
  return segmenter.finish(wave.length());
}

void write_json(const std::vector<std::vector<Interval>> &batch) {
  std::cout << '[';
  for (std::size_t i = 0; i < batch.size(); ++i) {
    std::cout << (i == 0 ? "[" : ",[");
    const auto &window = batch[i];
    for (std::size_t j = 0; j < window.size(); ++j) {
      const auto &[start, end] = window[j];
      std::cout << (j == 0 ? "[" : ",[") << start << ',' << end << ']';
    }
    std::cout << ']';
  }
  std::cout << "]\n";
}
} // namespace

int main(int argc, char *argv[]) {
  if (argc < 5 || std::string_view(argv[1]) != "--model" ||
      std::string_view(argv[3]) != "--") {
    std::cerr << "usage: armadarr-silero-vad --model MODEL -- WAV...\n";
    return 1;
  }
  try {
    Ort::Env env(ORT_LOGGING_LEVEL_WARNING, "armadarr-silero-vad");
    Ort::SessionOptions options;
    options.SetIntraOpNumThreads(1);
    options.SetInterOpNumThreads(1);
    options.SetExecutionMode(ORT_SEQUENTIAL);
    // No other execution provider is registered; ONNX Runtime uses its CPU
    // provider.
    Ort::Session session(env, argv[2], options);
    std::vector<std::vector<Interval>> batch;
    for (int i = 4; i < argc; ++i) {
      try {
        batch.push_back(detect(session, argv[i]));
      } catch (const std::exception &err) {
        throw std::runtime_error(std::string(argv[i]) + ": " + err.what());
      }
    }
    write_json(batch);
    return std::cout ? 0 : 1;
  } catch (const std::exception &err) {
    std::cerr << "armadarr-silero-vad: " << err.what() << '\n';
    return 1;
  }
}
