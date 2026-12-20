#include "qoi.h"

#include <cstring>

bool qoi_parse_header(const uint8_t *data, size_t len, uint32_t &width, uint32_t &height) {
  if (data == nullptr || len < 14 || std::memcmp(data, "qoif", 4) != 0) {
    return false;
  }
  width = (static_cast<uint32_t>(data[4]) << 24) | (static_cast<uint32_t>(data[5]) << 16) |
          (static_cast<uint32_t>(data[6]) << 8) | data[7];
  height = (static_cast<uint32_t>(data[8]) << 24) | (static_cast<uint32_t>(data[9]) << 16) |
           (static_cast<uint32_t>(data[10]) << 8) | data[11];
  return width != 0 && height != 0 && data[12] >= 3 && data[12] <= 4 && data[13] <= 1;
}

uint8_t qoi_level(uint8_t r, uint8_t g, uint8_t b) {
  const uint8_t luma = static_cast<uint8_t>((r * 77 + g * 150 + b * 29) >> 8);
  if (luma < 43) {
    return 0;
  }
  if (luma < 128) {
    return 1;
  }
  if (luma < 213) {
    return 2;
  }
  return 3;
}

bool qoi_dither_white(uint8_t r, uint8_t g, uint8_t b, int page_x, int page_y) {
  const uint8_t level = qoi_level(r, g, b);
  const int cell = ((page_y & 1) << 1) | (page_x & 1);
  const bool black = level == 0 || (level == 1 && cell != 3) || (level == 2 && cell == 0);
  return !black;
}
