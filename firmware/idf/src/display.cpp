#include "display.h"

#include <algorithm>
#include <cmath>
#include <cstdio>
#include <cstring>
#include <vector>

#include <esp_heap_caps.h>
#include <esp_log.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>

#include "board.h"
#include "font5x7.h"
#include "panel.h"
#include "proto.h"

namespace {

constexpr const char *TAG = "display";

uint8_t *g_panel_buf = nullptr;
uint8_t *g_work_buf = nullptr;
bool g_panel_ready = false;
float g_temperature_c = NAN;
bool g_temperature_valid = false;

int normalize_rotation(int rotation) {
  rotation = ((rotation % 360) + 360) % 360;
  if (rotation == 90 || rotation == 180 || rotation == 270) {
    return rotation;
  }
  return 0;
}

void expected_dimensions(int rotation, int &w, int &h) {
  rotation = normalize_rotation(rotation);
  if (rotation == 90 || rotation == 270) {
    w = BOARD_HEIGHT;
    h = BOARD_WIDTH;
  } else {
    w = BOARD_WIDTH;
    h = BOARD_HEIGHT;
  }
}

inline void map_rotated(int x, int y, int w, int h, int rotation, int &dx, int &dy) {
  switch (normalize_rotation(rotation)) {
    case 90:
      dx = h - 1 - y;
      dy = x;
      break;
    case 180:
      dx = w - 1 - x;
      dy = h - 1 - y;
      break;
    case 270:
      dx = y;
      dy = w - 1 - x;
      break;
    default:
      dx = x;
      dy = y;
      break;
  }
}

// Framebuffer packing: Sticky 2 bpp (4 pixels/byte, high bits first), E1003
// 4 bpp (2 pixels/byte, high nibble for the even x pixel).
inline void set_pixel_in(uint8_t *buf, int x, int y, uint8_t level) {
  if (x < 0 || y < 0 || x >= BOARD_WIDTH || y >= BOARD_HEIGHT) {
    return;
  }
#if PAPERBOY_BOARD_E1003
  const size_t index = static_cast<size_t>(y) * BOARD_FRAME_STRIDE + (x >> 1);
  const uint8_t shift = (x & 1) ? 0 : 4;
  buf[index] = static_cast<uint8_t>((buf[index] & ~(0x0FU << shift)) | ((level & 0x0FU) << shift));
#else
  const size_t index = static_cast<size_t>(y) * BOARD_FRAME_STRIDE + (x >> 2);
  const uint8_t shift = static_cast<uint8_t>(6 - ((x & 3) * 2));
  buf[index] = static_cast<uint8_t>((buf[index] & ~(0x03U << shift)) | ((level & 0x03U) << shift));
#endif
}

inline uint8_t get_pixel_in(const uint8_t *buf, int x, int y) {
  if (x < 0 || y < 0 || x >= BOARD_WIDTH || y >= BOARD_HEIGHT) {
    return BOARD_WHITE_LEVEL;
  }
#if PAPERBOY_BOARD_E1003
  const uint8_t byte = buf[static_cast<size_t>(y) * BOARD_FRAME_STRIDE + (x >> 1)];
  return static_cast<uint8_t>((byte >> ((x & 1) ? 0 : 4)) & 0x0FU);
#else
  const uint8_t byte = buf[static_cast<size_t>(y) * BOARD_FRAME_STRIDE + (x >> 2)];
  const uint8_t shift = static_cast<uint8_t>(6 - ((x & 3) * 2));
  return static_cast<uint8_t>((byte >> shift) & 0x03U);
#endif
}

void set_rotated_pixel(int x, int y, int w, int h, int rotation, uint8_t level) {
  if (level == BOARD_WHITE_LEVEL) {
    return;  // buffer starts white
  }
  int dx, dy;
  map_rotated(x, y, w, h, rotation, dx, dy);
  set_pixel_in(g_panel_buf, dx, dy, level);
}

int qoi_level(uint8_t r, uint8_t g, uint8_t b) {
  const uint8_t luma = static_cast<uint8_t>((r * 77 + g * 150 + b * 29) >> 8);
#if PAPERBOY_BOARD_E1003
  return (luma * 15 + 127) / 255;
#else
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
#endif
}

int qoi_slot(uint32_t r, uint32_t g, uint32_t b, uint32_t a) {
  return static_cast<int>((r * 3 + g * 5 + b * 7 + a * 11) % 64);
}

// Rotate a packed page buffer into the panel buffer for diagnostic screens.
void rotate_page_buffer_to_panel(const uint8_t *src, int rotation) {
  std::memset(g_panel_buf, 0xFF, BOARD_FRAME_BYTES);
  rotation = normalize_rotation(rotation);
  if (rotation == 0) {
    std::memcpy(g_panel_buf, src, BOARD_FRAME_BYTES);
    return;
  }
#if !PAPERBOY_BOARD_E1003
  if (rotation == 180) {
    // Same convention as the Seeed dashboard: reverse byte order and the four
    // 2 bpp pixel groups inside every byte.
    for (size_t i = 0; i < BOARD_FRAME_BYTES; i++) {
      const uint8_t v = src[BOARD_FRAME_BYTES - 1 - i];
      g_panel_buf[i] = static_cast<uint8_t>(((v & 0x03U) << 6) | ((v & 0x0CU) << 2) | ((v & 0x30U) >> 2) |
                                            ((v & 0xC0U) >> 6));
    }
    return;
  }
#endif
  for (int y = 0; y < BOARD_HEIGHT; y++) {
    for (int x = 0; x < BOARD_WIDTH; x++) {
      const uint8_t level = get_pixel_in(src, x, y);
      if (level == BOARD_WHITE_LEVEL) {
        continue;
      }
      int dx, dy;
      map_rotated(x, y, BOARD_WIDTH, BOARD_HEIGHT, rotation, dx, dy);
      set_pixel_in(g_panel_buf, dx, dy, level);
    }
  }
}

void fill_page(uint8_t *buf, uint8_t level) {
#if PAPERBOY_BOARD_E1003
  const uint8_t byte = static_cast<uint8_t>(((level & 0x0F) << 4) | (level & 0x0F));
#else
  const uint8_t byte = static_cast<uint8_t>((level & 0x03) * 0x55);
#endif
  std::memset(buf, byte, BOARD_FRAME_BYTES);
}

void fill_rect(uint8_t *buf, int x, int y, int w, int h, uint8_t level) {
  const int x0 = std::max(0, x);
  const int y0 = std::max(0, y);
  const int x1 = std::min(BOARD_WIDTH, x + w);
  const int y1 = std::min(BOARD_HEIGHT, y + h);
  for (int yy = y0; yy < y1; yy++) {
    for (int xx = x0; xx < x1; xx++) {
      set_pixel_in(buf, xx, yy, level);
    }
  }
}

void draw_text_line(uint8_t *buf, int x, int y, const std::string &text, int scale, uint8_t level) {
  int cursor = x;
  for (char c : text) {
    const uint8_t *glyph = font5x7_glyph(c);
    for (int col = 0; col < 5; col++) {
      for (int row = 0; row < 7; row++) {
        if (glyph[col] & (1U << row)) {
          fill_rect(buf, cursor + col * scale, y + row * scale, scale, scale, level);
        }
      }
    }
    cursor += 6 * scale;
    if (cursor + 5 * scale >= BOARD_WIDTH - 4) {
      break;
    }
  }
}

bool paint_work_screen(const char *pass_log) {
  rotate_page_buffer_to_panel(g_work_buf, BOARD_COMPILED_ROTATION);
  ESP_LOGI(TAG, "%s", pass_log);
  const bool ok = display_paint_panel();
  if (ok) {
    pb_clear_shown();
  }
  return ok;
}

}  // namespace

uint8_t *display_panel_buffer() { return g_panel_buf; }
bool display_ready() { return g_panel_ready && g_panel_buf != nullptr && g_work_buf != nullptr; }

bool display_init() {
  if (g_panel_buf == nullptr) {
    g_panel_buf = static_cast<uint8_t *>(heap_caps_malloc(BOARD_FRAME_BYTES, MALLOC_CAP_SPIRAM | MALLOC_CAP_8BIT));
    if (g_panel_buf == nullptr) {
      ESP_LOGE(TAG, "panel buffer allocation in PSRAM failed");
      return false;
    }
  }
  if (g_work_buf == nullptr) {
    g_work_buf = static_cast<uint8_t *>(heap_caps_malloc(BOARD_FRAME_BYTES, MALLOC_CAP_SPIRAM | MALLOC_CAP_8BIT));
    if (g_work_buf == nullptr) {
      ESP_LOGE(TAG, "work buffer allocation in PSRAM failed");
      return false;
    }
  }
  std::memset(g_panel_buf, 0xFF, BOARD_FRAME_BYTES);
  std::memset(g_work_buf, 0xFF, BOARD_FRAME_BYTES);
  if (g_panel_ready) {
    return true;
  }
  g_panel_ready = panel_init();
  if (!g_panel_ready) {
    return false;
  }
  if (g_temperature_valid) {
    panel_set_temperature(g_temperature_c);
  }
  return true;
}

void display_set_temperature(float temperature_c) {
  g_temperature_c = temperature_c;
  g_temperature_valid = true;
  if (g_panel_ready) {
    panel_set_temperature(temperature_c);
  }
}

void display_sleep() {
  if (g_panel_ready) {
    panel_sleep();
  }
}

bool display_paint_panel() {
  if (!display_ready()) {
    return false;
  }
  return panel_paint_full(g_panel_buf);
}

bool display_paint_rect(int x, int y, int w, int h, DisplayRefreshMode mode) {
  if (!display_ready()) {
    return false;
  }
  return panel_paint_rect(g_panel_buf, x, y, w, h, mode);
}

DecodeResult display_decode_qoi(const uint8_t *data, size_t len, int total_rotation) {
  if (!display_ready() || data == nullptr) {
    return DecodeResult::NotQoi;
  }
  if (len < 14 || std::memcmp(data, "qoif", 4) != 0) {
    return DecodeResult::NotQoi;
  }
  const uint32_t width = (static_cast<uint32_t>(data[4]) << 24) | (static_cast<uint32_t>(data[5]) << 16) |
                         (static_cast<uint32_t>(data[6]) << 8) | data[7];
  const uint32_t height = (static_cast<uint32_t>(data[8]) << 24) | (static_cast<uint32_t>(data[9]) << 16) |
                          (static_cast<uint32_t>(data[10]) << 8) | data[11];
  if (width == 0 || height == 0 || data[12] < 3 || data[12] > 4 || data[13] > 1) {
    return DecodeResult::NotQoi;
  }
  int expected_w = 0, expected_h = 0;
  expected_dimensions(total_rotation, expected_w, expected_h);
  if (width != static_cast<uint32_t>(expected_w) || height != static_cast<uint32_t>(expected_h)) {
    ESP_LOGE(TAG, "QOI %ux%u does not fit rotated panel %dx%d", width, height, expected_w, expected_h);
    return DecodeResult::DoesNotFit;
  }

  std::memset(g_panel_buf, 0xFF, BOARD_FRAME_BYTES);
  uint8_t index[64][4];
  std::memset(index, 0, sizeof(index));
  uint8_t r = 0, g = 0, b = 0, a = 255;
  const uint8_t *p = data;
  const size_t size = len;
  const size_t total = static_cast<size_t>(width) * height;
  size_t i = 14, n = 0;
  uint32_t x = 0, y = 0;
  const int rotation = normalize_rotation(total_rotation);
  auto pixel = [&]() {
    const uint8_t level = static_cast<uint8_t>(qoi_level(r, g, b));
    set_rotated_pixel(static_cast<int>(x), static_cast<int>(y), expected_w, expected_h, rotation, level);
    n++;
    if (++x == width) {
      x = 0;
      y++;
    }
  };
  while (n < total) {
    if (i >= size) {
      return DecodeResult::NotQoi;
    }
    const uint8_t byte = p[i];
    if (byte == 0xfe) {
      if (i + 3 >= size) {
        return DecodeResult::NotQoi;
      }
      r = p[i + 1];
      g = p[i + 2];
      b = p[i + 3];
      i += 4;
      pixel();
    } else if (byte == 0xff) {
      if (i + 4 >= size) {
        return DecodeResult::NotQoi;
      }
      r = p[i + 1];
      g = p[i + 2];
      b = p[i + 3];
      a = p[i + 4];
      i += 5;
      pixel();
    } else if ((byte & 0xc0) == 0x00) {
      const uint8_t *c = index[byte & 0x3f];
      r = c[0];
      g = c[1];
      b = c[2];
      a = c[3];
      i++;
      pixel();
    } else if ((byte & 0xc0) == 0x40) {
      r = static_cast<uint8_t>(r + (((byte >> 4) & 0x03) - 2));
      g = static_cast<uint8_t>(g + (((byte >> 2) & 0x03) - 2));
      b = static_cast<uint8_t>(b + ((byte & 0x03) - 2));
      i++;
      pixel();
    } else if ((byte & 0xc0) == 0x80) {
      if (i + 1 >= size) {
        return DecodeResult::NotQoi;
      }
      const int dg = (byte & 0x3f) - 32;
      r = static_cast<uint8_t>(r + dg - 8 + ((p[i + 1] >> 4) & 0x0f));
      g = static_cast<uint8_t>(g + dg);
      b = static_cast<uint8_t>(b + dg - 8 + (p[i + 1] & 0x0f));
      i += 2;
      pixel();
    } else {
      const size_t run = (byte & 0x3f) + 1;
      i++;
      for (size_t k = 0; k < run && n < total; k++) {
        pixel();
      }
    }
    uint8_t *slot = index[qoi_slot(r, g, b, a)];
    slot[0] = r;
    slot[1] = g;
    slot[2] = b;
    slot[3] = a;
  }
  return DecodeResult::Ok;
}

DecodeResult display_decode_raw(const uint8_t *data, size_t len, int total_rotation) {
  if (!display_ready() || data == nullptr) {
    return DecodeResult::DoesNotFit;
  }
#if PAPERBOY_BOARD_E1003
  (void)len;
  (void)total_rotation;
  ESP_LOGE(TAG, "raw gray4 frame is not supported on the E1003 (use ?format=qoi)");
  return DecodeResult::RawSize;
#else
  int expected_w = 0, expected_h = 0;
  expected_dimensions(total_rotation, expected_w, expected_h);
  const size_t expected_len = static_cast<size_t>(expected_w) * static_cast<size_t>(expected_h) / 4;
  if (len != expected_len) {
    ESP_LOGE(TAG, "raw gray4 frame is %u bytes, expected %u for %dx%d", static_cast<unsigned>(len),
             static_cast<unsigned>(expected_len), expected_w, expected_h);
    return DecodeResult::RawSize;
  }
  std::memset(g_panel_buf, 0xFF, BOARD_FRAME_BYTES);
  const int rotation = normalize_rotation(total_rotation);
  const int stride = (expected_w + 3) / 4;
  for (int y = 0; y < expected_h; y++) {
    for (int x = 0; x < expected_w; x++) {
      const uint8_t byte = data[static_cast<size_t>(y) * stride + (x >> 2)];
      const uint8_t shift = static_cast<uint8_t>(6 - ((x & 3) * 2));
      const uint8_t level = static_cast<uint8_t>((byte >> shift) & 0x03U);
      if (level != 3) {
        int dx, dy;
        map_rotated(x, y, expected_w, expected_h, rotation, dx, dy);
        set_pixel_in(g_panel_buf, dx, dy, level);
      }
    }
  }
  return DecodeResult::Ok;
#endif
}

bool display_show_text(const std::string &text) {
  if (!display_ready() || g_work_buf == nullptr) {
    return false;
  }
  const int scale = BOARD_TEXT_SCALE;
  const int margin = BOARD_WIDTH > 1000 ? 48 : 32;
  const size_t max_chars = static_cast<size_t>((BOARD_WIDTH - 2 * margin) / (6 * scale));
  fill_page(g_work_buf, BOARD_WHITE_LEVEL);
  int x = margin;
  int y = margin;
  std::string current;
  auto flush_line = [&]() {
    if (y + 7 * scale > BOARD_HEIGHT - margin) {
      return;
    }
    draw_text_line(g_work_buf, x, y, current, scale, 0);
    y += 9 * scale;
  };
  for (size_t i = 0; i <= text.size(); i++) {
    const char c = i < text.size() ? text[i] : '\n';
    if (c == '\n') {
      flush_line();
      current.clear();
      continue;
    }
    if (current.size() >= max_chars) {
      flush_line();
      current.clear();
    }
    current += c;
  }
  rotate_page_buffer_to_panel(g_work_buf, BOARD_COMPILED_ROTATION);
  const bool ok = display_paint_panel();
  if (ok) {
    pb_clear_shown();
  }
  return ok;
}

bool display_run_selftest() {
  if (!display_ready() || g_work_buf == nullptr) {
    return false;
  }
#if PAPERBOY_BOARD_E1003
  // Pass 1: 16 vertical tone bars, black (0) to white (15), with labels.
  fill_page(g_work_buf, BOARD_WHITE_LEVEL);
  draw_text_line(g_work_buf, 48, 32, "PAPERBOY E1003 SPIKE SELFTEST 1 - 16 LEVEL RAMP", 4, 0);
  const int bar_w = BOARD_WIDTH / 16;
  const int bar_y = 180;
  const int bar_h = 1024;
  for (int i = 0; i < 16; i++) {
    fill_rect(g_work_buf, i * bar_w, bar_y, bar_w, bar_h, static_cast<uint8_t>(i));
    char label[8];
    std::snprintf(label, sizeof(label), "%d", i);
    const int label_w = static_cast<int>(std::strlen(label)) * 6 * 2;
    draw_text_line(g_work_buf, i * bar_w + (bar_w - label_w) / 2, 138, label, 2, 0);
  }
  draw_text_line(g_work_buf, 48, 1260, "0 BLACK  ..  7 MID  ..  15 WHITE", 3, 0);
  bool ok = paint_work_screen("selftest pass 1: 16-level ramp");
  vTaskDelay(pdMS_TO_TICKS(2000));

  // Pass 2: 16 gray blocks, repeated ramp stripes, checker patch and a white
  // block to expose migration/ghosting from pass 1.
  fill_page(g_work_buf, BOARD_WHITE_LEVEL);
  draw_text_line(g_work_buf, 48, 32, "PAPERBOY E1003 SPIKE SELFTEST 2 - GRAY / GHOST", 4, 0);
  for (int i = 0; i < 16; i++) {
    fill_rect(g_work_buf, 64 + i * 108, 120, 108, 160, static_cast<uint8_t>(i));
  }
  for (int stripe = 0; stripe < 32; stripe++) {
    fill_rect(g_work_buf, 64 + stripe * 54, 320, 54, 140, static_cast<uint8_t>(stripe % 16));
  }
  for (int y = 520; y < 760; y += 8) {
    for (int x = 64; x < 760; x += 8) {
      const bool ink = (((x / 8) + (y / 8)) & 1) == 0;
      fill_rect(g_work_buf, x, y, 8, 8, ink ? 0 : 15);
    }
  }
  fill_rect(g_work_buf, 900, 520, 800, 260, 15);
  fill_rect(g_work_buf, 900, 520, 800, 4, 0);
  fill_rect(g_work_buf, 900, 520, 4, 260, 0);
  fill_rect(g_work_buf, 900, 776, 800, 4, 0);
  fill_rect(g_work_buf, 1696, 520, 4, 260, 0);
  ok = paint_work_screen("selftest pass 2: 16-level blocks and ghost pattern") && ok;
  vTaskDelay(pdMS_TO_TICKS(2000));

  // Pass 3: partial rectangle refresh from the persistent framebuffer. GC16 is
  // the default partial policy; DU is explicit for a binary fast patch. The
  // E1003 compiled rotation is 0, so framebuffer coordinates match the glass.
  // The driver widens each box to 32-pixel controller boundaries: x=900,w=400
  // becomes controller 544..992 (w=448), logical 880..1328; x=250,w=300
  // becomes controller 1312..1632 (w=320), logical 240..560.
  fill_rect(g_panel_buf, 900, 900, 400, 200, 0);
  draw_text_line(g_panel_buf, 924, 960, "PARTIAL GC16", 4, 15);
  ESP_LOGI(TAG, "selftest pass 3: partial GC16 rectangle");
  const bool partial_gc16 = display_paint_rect(900, 900, 400, 200, DisplayRefreshMode::GC16);
  ok = ok && partial_gc16;
  vTaskDelay(pdMS_TO_TICKS(2000));

  fill_rect(g_panel_buf, 250, 900, 300, 200, 0);
  fill_rect(g_panel_buf, 258, 908, 284, 184, 15);
  draw_text_line(g_panel_buf, 278, 960, "DU BIN", 4, 0);
  ESP_LOGI(TAG, "selftest pass 3b: partial DU rectangle");
  const bool partial_du = display_paint_rect(250, 900, 300, 200, DisplayRefreshMode::DU);
  ok = ok && partial_du;
  vTaskDelay(pdMS_TO_TICKS(2000));
  ESP_LOGI(TAG, "selftest %s", ok ? "done" : "failed");
  return ok;
#else
  // Pass 1: four-level vertical color bars.
  fill_page(g_work_buf, 3);
  draw_text_line(g_work_buf, 32, 24, "PAPERBOY IDF SPIKE SELFTEST 1 - COLOR BARS", 2, 0);
  const uint8_t levels[4] = {0, 1, 2, 3};
  for (int bar = 0; bar < 8; bar++) {
    fill_rect(g_work_buf, bar * 100, 96, 100, 288, levels[bar % 4]);
  }
  draw_text_line(g_work_buf, 32, 412, "0 BLACK  1 DARK  2 LIGHT  3 WHITE", 2, 0);
  bool ok = paint_work_screen("selftest pass 1: color bars");
  vTaskDelay(pdMS_TO_TICKS(2000));

  // Pass 2: four-level ramp with white areas and a checker patch to inspect
  // migration and ghosting from pass 1.
  fill_page(g_work_buf, 3);
  draw_text_line(g_work_buf, 32, 24, "PAPERBOY IDF SPIKE SELFTEST 2 - RAMP / GHOST", 2, 0);
  for (int col = 0; col < 4; col++) {
    fill_rect(g_work_buf, col * 200, 88, 200, 120, levels[col]);
  }
  // 32 vertical stripes cycling through the four levels (repeated step ramp).
  for (int stripe = 0; stripe < 32; stripe++) {
    fill_rect(g_work_buf, stripe * 25, 224, 25, 96, levels[stripe % 4]);
  }
  // 8-pixel checker patch plus a solid white block.
  for (int y = 344; y < 440; y += 8) {
    for (int x = 32; x < 360; x += 8) {
      const bool ink = (((x / 8) + (y / 8)) & 1) == 0;
      fill_rect(g_work_buf, x, y, 8, 8, ink ? 0 : 3);
    }
  }
  fill_rect(g_work_buf, 400, 344, 368, 96, 3);
  fill_rect(g_work_buf, 400, 344, 2, 96, 0);
  fill_rect(g_work_buf, 400, 344, 368, 2, 0);
  ok = paint_work_screen("selftest pass 2: four-level ramp and ghosting pattern") && ok;
  vTaskDelay(pdMS_TO_TICKS(2000));
  ESP_LOGI(TAG, "selftest %s", ok ? "done" : "failed");
  return ok;
#endif
}
