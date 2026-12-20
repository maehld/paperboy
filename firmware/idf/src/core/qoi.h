// Shared QOI decoder, gray4 levels and mono dither (ADR 0072, 0229).
#pragma once

#include <cstddef>
#include <cstdint>

bool qoi_parse_header(const uint8_t *data, size_t len, uint32_t &width, uint32_t &height);
uint8_t qoi_level(uint8_t r, uint8_t g, uint8_t b);
bool qoi_dither_white(uint8_t r, uint8_t g, uint8_t b, int page_x, int page_y);

// Walks a complete QOI stream and calls pixel(x, y, r, g, b) for every pixel.
// Returns false for a malformed or short stream.
template <typename PixelFn>
bool qoi_decode(const uint8_t *data, size_t len, uint32_t width, uint32_t height, PixelFn &&pixel) {
  uint8_t index[64][4];
  for (int i = 0; i < 64; i++) {
    for (int c = 0; c < 4; c++) {
      index[i][c] = 0;
    }
  }
  uint8_t r = 0, g = 0, b = 0, a = 255;
  const size_t total = static_cast<size_t>(width) * static_cast<size_t>(height);
  size_t i = 14, n = 0;
  uint32_t x = 0, y = 0;
  auto emit = [&]() {
    pixel(static_cast<int>(x), static_cast<int>(y), r, g, b);
    n++;
    if (++x == width) {
      x = 0;
      y++;
    }
  };
  auto hash = [](uint8_t cr, uint8_t cg, uint8_t cb, uint8_t ca) {
    return static_cast<int>((cr * 3 + cg * 5 + cb * 7 + ca * 11) % 64);
  };
  while (n < total) {
    if (i >= len || data == nullptr) {
      return false;
    }
    const uint8_t byte = data[i];
    if (byte == 0xfe) {
      if (i + 3 >= len) {
        return false;
      }
      r = data[i + 1];
      g = data[i + 2];
      b = data[i + 3];
      i += 4;
      emit();
    } else if (byte == 0xff) {
      if (i + 4 >= len) {
        return false;
      }
      r = data[i + 1];
      g = data[i + 2];
      b = data[i + 3];
      a = data[i + 4];
      i += 5;
      emit();
    } else if ((byte & 0xc0) == 0x00) {
      const uint8_t *c = index[byte & 0x3f];
      r = c[0];
      g = c[1];
      b = c[2];
      a = c[3];
      i++;
      emit();
    } else if ((byte & 0xc0) == 0x40) {
      r = static_cast<uint8_t>(r + (((byte >> 4) & 0x03) - 2));
      g = static_cast<uint8_t>(g + (((byte >> 2) & 0x03) - 2));
      b = static_cast<uint8_t>(b + ((byte & 0x03) - 2));
      i++;
      emit();
    } else if ((byte & 0xc0) == 0x80) {
      if (i + 1 >= len) {
        return false;
      }
      const int dg = (byte & 0x3f) - 32;
      r = static_cast<uint8_t>(r + dg - 8 + ((data[i + 1] >> 4) & 0x0f));
      g = static_cast<uint8_t>(g + dg);
      b = static_cast<uint8_t>(b + dg - 8 + (data[i + 1] & 0x0f));
      i += 2;
      emit();
    } else {
      const size_t run = (byte & 0x3f) + 1;
      i++;
      for (size_t k = 0; k < run && n < total; k++) {
        emit();
      }
    }
    uint8_t *slot = index[hash(r, g, b, a)];
    slot[0] = r;
    slot[1] = g;
    slot[2] = b;
    slot[3] = a;
  }
  return true;
}
