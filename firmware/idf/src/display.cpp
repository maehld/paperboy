#include "display.h"

#include <algorithm>
#include <cmath>
#include <cstring>

#include <esp_heap_caps.h>
#include <esp_log.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>

#include "board.h"
#include "font5x7.h"
#include "font_go_mono_bold.h"
#include "font_inter_medium.h"
#include "panel.h"
#include "proto.h"
#include "qoi.h"
#include "version.h"

namespace {

constexpr const char *TAG = "display";

uint8_t *g_panel_buf = nullptr;
uint8_t *g_work_buf = nullptr;
uint8_t *g_mono_buf = nullptr;
bool g_panel_ready = false;
float g_temperature_c = NAN;
bool g_temperature_valid = false;
int g_mono_partials = 0;
bool g_mono_full_ready = false;
bool g_mono_dirty_valid = false;
int g_mono_dirty_x = 0;
int g_mono_dirty_y = 0;
int g_mono_dirty_w = 0;
int g_mono_dirty_h = 0;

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

inline void set_panel_pixel(uint8_t *panel, int dx, int dy, uint8_t level) {
  if (dx < 0 || dy < 0 || dx >= BOARD_WIDTH || dy >= BOARD_HEIGHT) {
    return;
  }
  const size_t index = static_cast<size_t>(dy) * BOARD_FRAME_STRIDE + (dx >> 2);
  const uint8_t shift = static_cast<uint8_t>(6 - ((dx & 3) * 2));
  panel[index] = static_cast<uint8_t>((panel[index] & ~(0x03U << shift)) | ((level & 0x03U) << shift));
}

inline void set_mono_pixel(uint8_t *mono, int dx, int dy, bool white) {
  if (dx < 0 || dy < 0 || dx >= BOARD_WIDTH || dy >= BOARD_HEIGHT) {
    return;
  }
  const size_t index = static_cast<size_t>(dy) * BOARD_MONO_STRIDE + (dx >> 3);
  const uint8_t mask = static_cast<uint8_t>(0x80U >> (dx & 7));
  if (white) {
    mono[index] |= mask;
  } else {
    mono[index] = static_cast<uint8_t>(mono[index] & ~mask);
  }
}

void include_mono_dirty_rect(int page_x, int page_y, int page_w, int page_h, int expected_w, int expected_h,
                             int rotation) {
  const int xs[2] = {page_x, page_x + page_w - 1};
  const int ys[2] = {page_y, page_y + page_h - 1};
  int min_x = BOARD_WIDTH;
  int min_y = BOARD_HEIGHT;
  int max_x = -1;
  int max_y = -1;
  for (int ix = 0; ix < 2; ix++) {
    for (int iy = 0; iy < 2; iy++) {
      int dx = 0, dy = 0;
      map_rotated(xs[ix], ys[iy], expected_w, expected_h, rotation, dx, dy);
      min_x = std::min(min_x, dx);
      min_y = std::min(min_y, dy);
      max_x = std::max(max_x, dx);
      max_y = std::max(max_y, dy);
    }
  }
  if (max_x < min_x || max_y < min_y) {
    return;
  }
  const int x1 = min_x;
  const int y1 = min_y;
  const int x2 = max_x + 1;
  const int y2 = max_y + 1;
  if (!g_mono_dirty_valid) {
    g_mono_dirty_x = x1;
    g_mono_dirty_y = y1;
    g_mono_dirty_w = x2 - x1;
    g_mono_dirty_h = y2 - y1;
    g_mono_dirty_valid = true;
    return;
  }
  const int ux1 = std::min(g_mono_dirty_x, x1);
  const int uy1 = std::min(g_mono_dirty_y, y1);
  const int ux2 = std::max(g_mono_dirty_x + g_mono_dirty_w, x2);
  const int uy2 = std::max(g_mono_dirty_y + g_mono_dirty_h, y2);
  g_mono_dirty_x = ux1;
  g_mono_dirty_y = uy1;
  g_mono_dirty_w = ux2 - ux1;
  g_mono_dirty_h = uy2 - uy1;
}

void set_rotated_pixel(int x, int y, int w, int h, int rotation, uint8_t level) {
  if (level == 3) {
    return;  // panel buffer starts white (0xFF)
  }
  int dx, dy;
  map_rotated(x, y, w, h, rotation, dx, dy);
  set_panel_pixel(g_panel_buf, dx, dy, level);
}

void ensure_work_buffer() {
  if (g_work_buf == nullptr) {
    g_work_buf = static_cast<uint8_t *>(heap_caps_malloc(BOARD_FRAME_BYTES, MALLOC_CAP_SPIRAM | MALLOC_CAP_8BIT));
  }
}

void reset_mono_partial_state() {
  g_mono_partials = 0;
  g_mono_full_ready = false;
  g_mono_dirty_valid = false;
}

// Rotate a packed 800x480 gray4 page buffer (stride 200) into the panel buffer.
void rotate_page_buffer_to_panel(const uint8_t *src, int rotation) {
  std::memset(g_panel_buf, 0xFF, BOARD_FRAME_BYTES);
  rotation = normalize_rotation(rotation);
  const int w = BOARD_WIDTH;
  const int h = BOARD_HEIGHT;
  const size_t stride = BOARD_FRAME_STRIDE;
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
  for (int y = 0; y < h; y++) {
    for (int x = 0; x < w; x++) {
      const uint8_t byte = src[static_cast<size_t>(y) * stride + (x >> 2)];
      const uint8_t shift = static_cast<uint8_t>(6 - ((x & 3) * 2));
      const uint8_t level = static_cast<uint8_t>((byte >> shift) & 0x03U);
      if (level != 3) {
        int dx, dy;
        map_rotated(x, y, w, h, rotation, dx, dy);
        set_panel_pixel(g_panel_buf, dx, dy, level);
      }
    }
  }
}

void fill_page(uint8_t *buf, uint8_t level) {
  const uint8_t byte = static_cast<uint8_t>((level & 3) * 0x55);
  std::memset(buf, byte, BOARD_FRAME_BYTES);
}

void page_pixel(uint8_t *buf, int x, int y, uint8_t level) {
  if (x < 0 || y < 0 || x >= BOARD_WIDTH || y >= BOARD_HEIGHT) {
    return;
  }
  const size_t idx = static_cast<size_t>(y) * BOARD_FRAME_STRIDE + (x >> 2);
  const uint8_t shift = static_cast<uint8_t>(6 - ((x & 3) * 2));
  buf[idx] = static_cast<uint8_t>((buf[idx] & ~(0x03U << shift)) | ((level & 0x03U) << shift));
}

void fill_rect(uint8_t *buf, int x, int y, int w, int h, uint8_t level) {
  for (int yy = y; yy < y + h; yy++) {
    for (int xx = x; xx < x + w; xx++) {
      page_pixel(buf, xx, yy, level);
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

const PbFontGlyph *font_glyph(const PbFont &font, unsigned char code) {
  for (size_t i = 0; i < font.count; i++) {
    if (font.glyphs[i].code == code) {
      return &font.glyphs[i];
    }
  }
  for (size_t i = 0; i < font.count; i++) {
    if (font.glyphs[i].code == '?') {
      return &font.glyphs[i];
    }
  }
  return nullptr;
}

int font_text_width(const PbFont &font, const std::string &text) {
  int width = 0;
  for (unsigned char code : text) {
    const PbFontGlyph *glyph = font_glyph(font, code);
    if (glyph != nullptr) {
      width += glyph->advance;
    }
  }
  return width;
}

void draw_font_text(uint8_t *buf, const PbFont &font, int x, int baseline, const std::string &text) {
  int pen = x;
  for (unsigned char code : text) {
    const PbFontGlyph *glyph = font_glyph(font, code);
    if (glyph == nullptr) {
      continue;
    }
    const int row_bytes = (glyph->width + 3) / 4;
    for (int row = 0; row < glyph->height; row++) {
      const uint8_t *row_data =
          font.data + glyph->offset + static_cast<size_t>(row) * static_cast<size_t>(row_bytes);
      for (int col = 0; col < glyph->width; col++) {
        const uint8_t alpha =
            static_cast<uint8_t>((row_data[col / 4] >> (6 - (col % 4) * 2)) & 0x03U);
        if (alpha == 0) {
          continue;
        }
        page_pixel(buf, pen + glyph->left + col, baseline - glyph->top + row,
                   static_cast<uint8_t>(3 - alpha));
      }
    }
    pen += glyph->advance;
  }
}

void draw_font_centered(uint8_t *buf, const PbFont &font, int center_x, int baseline,
                        const std::string &text) {
  draw_font_text(buf, font, center_x - font_text_width(font, text) / 2, baseline, text);
}

void draw_font_right(uint8_t *buf, const PbFont &font, int right_x, int baseline,
                     const std::string &text) {
  draw_font_text(buf, font, right_x - font_text_width(font, text), baseline, text);
}

void draw_wrapped_font_text(uint8_t *buf, const PbFont &font, int x, int top, int max_width,
                            int line_height, const std::string &text) {
  int y = top;
  size_t start = 0;
  while (start <= text.size()) {
    const size_t end = text.find('\n', start);
    std::string line = text.substr(start, end == std::string::npos ? std::string::npos : end - start);
    if (line.empty()) {
      y += line_height;
    } else {
      while (!line.empty()) {
        if (y + font.ascent > BOARD_HEIGHT - 4) {
          return;
        }
        int used = 0;
        size_t fit = 0;
        while (fit < line.size()) {
          const PbFontGlyph *glyph =
              font_glyph(font, static_cast<unsigned char>(line[fit]));
          const int advance = glyph != nullptr ? glyph->advance : 0;
          if (used + advance > max_width && fit > 0) {
            break;
          }
          used += advance;
          fit++;
        }
        if (fit == 0) {
          fit = 1;
        }
        size_t cut = fit;
        if (fit < line.size() && line[fit] != ' ') {
          const size_t space = line.rfind(' ', fit);
          if (space != std::string::npos && space > 0) {
            cut = space;
          }
        }
        draw_font_text(buf, font, x, y + font.ascent, line.substr(0, cut));
        y += line_height;
        size_t next = cut;
        while (next < line.size() && line[next] == ' ') {
          next++;
        }
        line.erase(0, next);
      }
    }
    if (end == std::string::npos) {
      break;
    }
    start = end + 1;
  }
}

// The mark of Paperboy's logo (docs/logo): a page of four by three cells of
// 16 units, a frame of 3 units with the top-right corner turned down, dividers
// of 2 units and one cell drawn by a widget. Same geometry as `pb_logo_ink`
// (ADR 0095); every shape is filled and scales to any height.
bool logo_ink(float x, float y) {
  if (x < 0 || y < 0 || x >= 64.0f || y >= 48.0f) {
    return false;
  }
  if (x - y > 48.0f) {
    return false;
  }
  if (x >= 3.0f && x < 61.0f && y >= 3.0f && y < 45.0f && x - y <= 43.757f) {
    if ((x >= 15.0f && x < 17.0f) || (x >= 31.0f && x < 33.0f) ||
        (x >= 47.0f && x < 49.0f && y < 16.0f)) {
      return true;
    }
    if ((y >= 15.0f && y < 17.0f) || (y >= 31.0f && y < 33.0f)) {
      return true;
    }
    if (x < 16.0f && y >= 32.0f) {
      return true;
    }
    return x >= 48.0f && y < 16.0f;
  }
  return true;
}

void draw_logo_mark(uint8_t *buf, int x, int y, int height) {
  const int width = static_cast<int>(height * 64.0f / 48.0f + 0.5f);
  if (width < 1 || height < 1) {
    return;
  }
  for (int row = 0; row < height; row++) {
    const float v = (row + 0.5f) * 48.0f / static_cast<float>(height);
    for (int col = 0; col < width; col++) {
      const float u = (col + 0.5f) * 64.0f / static_cast<float>(width);
      if (logo_ink(u, v)) {
        page_pixel(buf, x + col, y + row, 0);
      }
    }
  }
}

void draw_logo_lockup(uint8_t *buf, int center_x, int y, int height, const PbFont &wordmark) {
  const int mark_width = static_cast<int>(height * 64.0f / 48.0f + 0.5f);
  const int gap = static_cast<int>(height * 16.66f / 48.0f + 0.5f);
  const int word_width = font_text_width(wordmark, "paperboy");
  const int x = center_x - (mark_width + gap + word_width) / 2;
  draw_logo_mark(buf, x, y, height);
  draw_font_text(buf, wordmark, x + mark_width + gap,
                 y + static_cast<int>(height * 0.80f + 0.5f), "paperboy");
}

bool paint_status_screen() {
  rotate_page_buffer_to_panel(g_work_buf, BOARD_COMPILED_ROTATION);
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
  reset_mono_partial_state();
  if (g_panel_buf == nullptr) {
    g_panel_buf = static_cast<uint8_t *>(heap_caps_malloc(BOARD_FRAME_BYTES, MALLOC_CAP_SPIRAM | MALLOC_CAP_8BIT));
    if (g_panel_buf == nullptr) {
      ESP_LOGE(TAG, "panel buffer allocation in PSRAM failed");
      return false;
    }
  }
  ensure_work_buffer();
  if (g_work_buf == nullptr) {
    ESP_LOGE(TAG, "work buffer allocation in PSRAM failed");
    return false;
  }
  if (g_mono_buf == nullptr) {
    g_mono_buf = static_cast<uint8_t *>(heap_caps_malloc(BOARD_MONO_BYTES, MALLOC_CAP_SPIRAM | MALLOC_CAP_8BIT));
    if (g_mono_buf == nullptr) {
      ESP_LOGE(TAG, "mono buffer allocation in PSRAM failed");
      return false;
    }
  }
  std::memset(g_panel_buf, 0xFF, BOARD_FRAME_BYTES);
  std::memset(g_work_buf, 0xFF, BOARD_FRAME_BYTES);
  std::memset(g_mono_buf, 0xFF, BOARD_MONO_BYTES);

  if (g_panel_ready) {
    return true;
  }
  if (!panel_init()) {
    return false;
  }
  g_panel_ready = true;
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
  if (!panel_paint_gray4(g_panel_buf)) {
    return false;
  }
  g_mono_partials = 0;
  g_mono_full_ready = false;
  g_mono_dirty_valid = false;
  return true;
}

DecodeResult display_decode_qoi(const uint8_t *data, size_t len, int total_rotation) {
  if (!display_ready() || data == nullptr) {
    return DecodeResult::NotQoi;
  }
  uint32_t width = 0, height = 0;
  if (!qoi_parse_header(data, len, width, height)) {
    return DecodeResult::NotQoi;
  }
  int expected_w = 0, expected_h = 0;
  expected_dimensions(total_rotation, expected_w, expected_h);
  if (width != static_cast<uint32_t>(expected_w) || height != static_cast<uint32_t>(expected_h)) {
    ESP_LOGE(TAG, "QOI %ux%u does not fit rotated panel %dx%d", width, height, expected_w, expected_h);
    return DecodeResult::DoesNotFit;
  }
  std::memset(g_panel_buf, 0xFF, BOARD_FRAME_BYTES);
  const int rotation = normalize_rotation(total_rotation);
  if (!qoi_decode(data, len, width, height, [&](int x, int y, uint8_t r, uint8_t g, uint8_t b) {
        const uint8_t level = static_cast<uint8_t>(qoi_level(r, g, b));
        set_rotated_pixel(x, y, expected_w, expected_h, rotation, level);
      })) {
    return DecodeResult::NotQoi;
  }
  return DecodeResult::Ok;
}

DecodeResult display_decode_qoi_mono(const uint8_t *data, size_t len, int total_rotation) {
  if (!display_ready() || g_mono_buf == nullptr || data == nullptr) {
    return DecodeResult::NotQoi;
  }
  uint32_t width = 0, height = 0;
  if (!qoi_parse_header(data, len, width, height)) {
    return DecodeResult::NotQoi;
  }
  int expected_w = 0, expected_h = 0;
  expected_dimensions(total_rotation, expected_w, expected_h);
  if (width != static_cast<uint32_t>(expected_w) || height != static_cast<uint32_t>(expected_h)) {
    ESP_LOGE(TAG, "QOI %ux%u does not fit rotated panel %dx%d", width, height, expected_w, expected_h);
    return DecodeResult::DoesNotFit;
  }
  std::memset(g_mono_buf, 0xFF, BOARD_MONO_BYTES);
  g_mono_dirty_valid = false;
  const int rotation = normalize_rotation(total_rotation);
  if (!qoi_decode(data, len, width, height, [&](int x, int y, uint8_t r, uint8_t g, uint8_t b) {
        int dx = 0, dy = 0;
        map_rotated(x, y, expected_w, expected_h, rotation, dx, dy);
        set_mono_pixel(g_mono_buf, dx, dy, qoi_dither_white(r, g, b, x, y));
      })) {
    return DecodeResult::NotQoi;
  }
  return DecodeResult::Ok;
}

DecodeResult display_decode_qoi_mono_patch(const uint8_t *data, size_t len, int total_rotation, int x, int y,
                                           int width, int height) {
  if (!display_ready() || g_mono_buf == nullptr || data == nullptr) {
    return DecodeResult::NotQoi;
  }
  int expected_w = 0, expected_h = 0;
  expected_dimensions(total_rotation, expected_w, expected_h);
  if (width <= 0 || height <= 0 || width > expected_w || height > expected_h || x < 0 || y < 0 ||
      x > expected_w - width || y > expected_h - height) {
    ESP_LOGE(TAG, "patch %dx%d at %d,%d does not fit rotated page %dx%d", width, height, x, y, expected_w, expected_h);
    return DecodeResult::DoesNotFit;
  }
  uint32_t qw = 0, qh = 0;
  if (!qoi_parse_header(data, len, qw, qh)) {
    return DecodeResult::NotQoi;
  }
  if (qw != static_cast<uint32_t>(width) || qh != static_cast<uint32_t>(height)) {
    ESP_LOGE(TAG, "patch QOI %ux%u does not fit rectangle %dx%d", qw, qh, width, height);
    return DecodeResult::DoesNotFit;
  }
  const int rotation = normalize_rotation(total_rotation);
  const bool ok =
      qoi_decode(data, len, qw, qh, [&](int px, int py, uint8_t r, uint8_t g, uint8_t b) {
        const int page_x = x + px;
        const int page_y = y + py;
        int dx = 0, dy = 0;
        map_rotated(page_x, page_y, expected_w, expected_h, rotation, dx, dy);
        set_mono_pixel(g_mono_buf, dx, dy, qoi_dither_white(r, g, b, page_x, page_y));
      });
  if (!ok) {
    return DecodeResult::NotQoi;
  }
  include_mono_dirty_rect(x, y, width, height, expected_w, expected_h, rotation);
  return DecodeResult::Ok;
}

bool display_paint_mono_full() {
  if (!display_ready() || g_mono_buf == nullptr) {
    return false;
  }
  if (!panel_paint_mono_full(g_mono_buf)) {
    return false;
  }
  g_mono_partials = 0;
  g_mono_full_ready = true;
  g_mono_dirty_valid = false;
  return true;
}

bool display_paint_mono_partial() {
  if (!display_ready() || g_mono_buf == nullptr) {
    return false;
  }
  if (!g_mono_full_ready || g_mono_partials >= BOARD_MONO_PARTIAL_LIMIT) {
    ESP_LOGI(TAG, "mono full refresh after %d partial updates", g_mono_partials);
    return display_paint_mono_full();
  }
  if (!g_mono_dirty_valid || g_mono_dirty_w <= 0 || g_mono_dirty_h <= 0) {
    ESP_LOGW(TAG, "mono partial update without a decoded patch");
    return false;
  }
  // The component aligns x to 8-pixel bounds and builds the native buffer
  // from a source window that starts at bit 0. Expand the dirty rectangle to
  // the same byte-aligned bounds and crop the real mono pixels, so the margins
  // keep the current overlay instead of being filled white.
  const int x0 = std::max(0, (g_mono_dirty_x / 8) * 8);
  const int x1 = std::min(BOARD_WIDTH, ((g_mono_dirty_x + g_mono_dirty_w + 7) / 8) * 8);
  const int y0 = std::max(0, g_mono_dirty_y);
  const int y1 = std::min(BOARD_HEIGHT, g_mono_dirty_y + g_mono_dirty_h);
  if (x0 >= x1 || y0 >= y1) {
    ESP_LOGW(TAG, "mono partial update has an empty aligned rectangle");
    return false;
  }
  const int width = x1 - x0;
  const int height = y1 - y0;
  const size_t row_bytes = static_cast<size_t>(width / 8);
  const size_t crop_len = row_bytes * static_cast<size_t>(height);
  uint8_t *crop = static_cast<uint8_t *>(heap_caps_malloc(crop_len, MALLOC_CAP_SPIRAM | MALLOC_CAP_8BIT));
  if (crop == nullptr) {
    crop = static_cast<uint8_t *>(heap_caps_malloc(crop_len, MALLOC_CAP_INTERNAL | MALLOC_CAP_8BIT));
  }
  if (crop == nullptr) {
    ESP_LOGE(TAG, "mono patch buffer allocation failed");
    return false;
  }
  const size_t src_byte_x = static_cast<size_t>(x0 / 8);
  for (int yy = 0; yy < height; yy++) {
    const uint8_t *src_row = g_mono_buf + static_cast<size_t>(y0 + yy) * BOARD_MONO_STRIDE + src_byte_x;
    std::memcpy(crop + static_cast<size_t>(yy) * row_bytes, src_row, row_bytes);
  }
  const bool ok = panel_paint_mono_partial(crop, static_cast<int>(row_bytes), x0, y0, width, height);
  heap_caps_free(crop);
  if (!ok) {
    return false;
  }
  g_mono_partials++;
  g_mono_dirty_valid = false;
  return true;
}

bool display_show_splash() {
  if (!display_ready() || g_work_buf == nullptr) {
    return false;
  }
  fill_page(g_work_buf, 3);
  const int y = (BOARD_HEIGHT - 200) / 2;
  draw_logo_lockup(g_work_buf, BOARD_WIDTH / 2, y, 132, pb_font_wordmark_large);
  draw_font_centered(g_work_buf, pb_font_version_large, BOARD_WIDTH / 2, y + 195,
                     std::string("v") + PAPERBOY_FW_VERSION);
  return paint_status_screen();
}

bool display_show_setup(const std::string &text) {
  if (!display_ready() || g_work_buf == nullptr) {
    return false;
  }
  fill_page(g_work_buf, 3);
  draw_logo_lockup(g_work_buf, BOARD_WIDTH / 2, 16, 56, pb_font_wordmark_small);
  draw_font_right(g_work_buf, pb_font_version_small, BOARD_WIDTH - 24, 48,
                  std::string("v") + PAPERBOY_FW_VERSION);
  draw_wrapped_font_text(g_work_buf, pb_font_setup, 24, 96, BOARD_WIDTH - 48, 32, text);
  return paint_status_screen();
}

bool display_show_update(const std::string &version) {
  if (!display_ready() || g_work_buf == nullptr) {
    return false;
  }
  fill_page(g_work_buf, 3);
  const int y = (BOARD_HEIGHT - 280) / 2;
  draw_logo_lockup(g_work_buf, BOARD_WIDTH / 2, y, 132, pb_font_wordmark_large);
  draw_font_centered(g_work_buf, pb_font_version_large, BOARD_WIDTH / 2, y + 195,
                     std::string("v") + version);
  draw_font_centered(g_work_buf, pb_font_setup, BOARD_WIDTH / 2, y + 235 + pb_font_setup.ascent,
                     "Installing update...");
  draw_font_centered(g_work_buf, pb_font_setup, BOARD_WIDTH / 2,
                     y + 235 + pb_font_setup.ascent + 32, "Do not power off");
  return paint_status_screen();
}

bool display_run_selftest() {
  if (!display_ready() || g_work_buf == nullptr) {
    return false;
  }
  // Pass 1: four-level vertical color bars.
  fill_page(g_work_buf, 3);
  draw_text_line(g_work_buf, 32, 24, "PAPERBOY IDF SELFTEST 1 - COLOR BARS", 2, 0);
  const uint8_t levels[4] = {0, 1, 2, 3};
  for (int bar = 0; bar < 8; bar++) {
    fill_rect(g_work_buf, bar * 100, 96, 100, 288, levels[bar % 4]);
  }
  draw_text_line(g_work_buf, 32, 412, "0 BLACK  1 DARK  2 LIGHT  3 WHITE", 2, 0);
  rotate_page_buffer_to_panel(g_work_buf, BOARD_COMPILED_ROTATION);
  ESP_LOGI(TAG, "selftest pass 1: color bars");
  bool ok = display_paint_panel();
  if (ok) {
    pb_clear_shown();
  }
  vTaskDelay(pdMS_TO_TICKS(2000));

  // Pass 2: four-level ramp with white areas and a checker patch to inspect
  // migration and ghosting from pass 1.
  fill_page(g_work_buf, 3);
  draw_text_line(g_work_buf, 32, 24, "PAPERBOY IDF SELFTEST 2 - RAMP / GHOST", 2, 0);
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
  rotate_page_buffer_to_panel(g_work_buf, BOARD_COMPILED_ROTATION);
  ESP_LOGI(TAG, "selftest pass 2: four-level ramp and ghosting pattern");
  ok = display_paint_panel() && ok;
  if (ok) {
    pb_clear_shown();
  }
  vTaskDelay(pdMS_TO_TICKS(2000));
  ESP_LOGI(TAG, "selftest %s", ok ? "done" : "failed");
  return ok;
}
