#include "display.h"

#include <algorithm>
#include <atomic>
#include <cmath>
#include <cstdio>
#include <cstring>

#include <esp_heap_caps.h>
#include <esp_log.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>

#include "board.h"
#include "font5x7.h"
#if PAPERBOY_BOARD_E1003
#include "font_go_mono_bold_e1003.h"
#include "font_inter_medium_e1003.h"
#include "font_inter_setup_e1003.h"
#else
#include "font_go_mono_bold.h"
#include "font_inter_medium.h"
#include "font_inter_setup.h"
#endif
#include "panel.h"
#include "panel_settings.h"
#include "proto.h"
#include "qoi.h"
#include "version.h"

namespace {

constexpr const char *TAG = "display";

// Status-screen lengths from the 800 x 480 reference scaled by the board.
constexpr int ui_px(int base) {
  return (base * BOARD_UI_SCALE_NUM + BOARD_UI_SCALE_DEN / 2) / BOARD_UI_SCALE_DEN;
}

uint8_t *g_panel_buf = nullptr;
uint8_t *g_work_buf = nullptr;
bool g_panel_ready = false;
float g_temperature_c = NAN;
bool g_temperature_valid = false;
// Tracks which buffer produced the last painted frame so applying panel
// settings can repaint the same view immediately (ADR 0087).
bool g_last_mono_overlay = false;
std::atomic<bool> g_settings_repaint_pending {false};

// Overlay update state shared by the 1 bpp mono buffer (Sticky/E1001) and the
// persistent gray16 buffer (E1003).
struct OverlayState {
  int partials = 0;
  bool full_ready = false;
  bool dirty_valid = false;
  int dirty_x = 0;
  int dirty_y = 0;
  int dirty_w = 0;
  int dirty_h = 0;
};

OverlayState g_overlay;
#if !PAPERBOY_BOARD_E1003
uint8_t *g_mono_buf = nullptr;
#endif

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

// Frame packing: Sticky 2 bpp (four pixels per byte, high bits first), E1003
// 4 bpp (two pixels per byte, high nibble for the even x pixel).
inline void set_buffer_pixel(uint8_t *buf, int x, int y, uint8_t level) {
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

inline uint8_t get_buffer_pixel(const uint8_t *buf, int x, int y) {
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

inline void set_panel_pixel(uint8_t *panel, int dx, int dy, uint8_t level) {
  set_buffer_pixel(panel, dx, dy, level);
}

#if !PAPERBOY_BOARD_E1003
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
#endif

bool mapped_rect_bounds(int page_x, int page_y, int page_w, int page_h, int expected_w, int expected_h,
                        int rotation, int &x1, int &y1, int &x2, int &y2) {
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
    return false;
  }
  x1 = min_x;
  y1 = min_y;
  x2 = max_x + 1;
  y2 = max_y + 1;
  return true;
}

void include_overlay_dirty_rect(int page_x, int page_y, int page_w, int page_h, int expected_w,
                                int expected_h, int rotation) {
  int x1 = 0, y1 = 0, x2 = 0, y2 = 0;
  if (!mapped_rect_bounds(page_x, page_y, page_w, page_h, expected_w, expected_h, rotation, x1, y1, x2, y2)) {
    return;
  }
  if (!g_overlay.dirty_valid) {
    g_overlay.dirty_x = x1;
    g_overlay.dirty_y = y1;
    g_overlay.dirty_w = x2 - x1;
    g_overlay.dirty_h = y2 - y1;
    g_overlay.dirty_valid = true;
    return;
  }
  const int ux1 = std::min(g_overlay.dirty_x, x1);
  const int uy1 = std::min(g_overlay.dirty_y, y1);
  const int ux2 = std::max(g_overlay.dirty_x + g_overlay.dirty_w, x2);
  const int uy2 = std::max(g_overlay.dirty_y + g_overlay.dirty_h, y2);
  g_overlay.dirty_x = ux1;
  g_overlay.dirty_y = uy1;
  g_overlay.dirty_w = ux2 - ux1;
  g_overlay.dirty_h = uy2 - uy1;
}

void set_rotated_pixel(int x, int y, int w, int h, int rotation, uint8_t level) {
  if (level == BOARD_WHITE_LEVEL) {
    return;  // panel buffer starts white (0xFF)
  }
  int dx, dy;
  map_rotated(x, y, w, h, rotation, dx, dy);
  set_panel_pixel(g_panel_buf, dx, dy, level);
}

inline uint8_t qoi_panel_level(uint8_t r, uint8_t g, uint8_t b) {
#if PAPERBOY_BOARD_E1003
  const uint8_t luma = static_cast<uint8_t>((r * 77 + g * 150 + b * 29) >> 8);
  return static_cast<uint8_t>((static_cast<int>(luma) * 15 + 127) / 255);
#else
  return qoi_level(r, g, b);
#endif
}

void ensure_work_buffer() {
  if (g_work_buf == nullptr) {
    g_work_buf = static_cast<uint8_t *>(heap_caps_malloc(BOARD_FRAME_BYTES, MALLOC_CAP_SPIRAM | MALLOC_CAP_8BIT));
  }
}

void reset_overlay_partial_state() { g_overlay = OverlayState{}; }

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
      const uint8_t level = get_buffer_pixel(src, x, y);
      if (level == BOARD_WHITE_LEVEL) {
        continue;
      }
      int dx, dy;
      map_rotated(x, y, BOARD_WIDTH, BOARD_HEIGHT, rotation, dx, dy);
      set_panel_pixel(g_panel_buf, dx, dy, level);
    }
  }
}

void fill_page(uint8_t *buf, uint8_t level) {
#if PAPERBOY_BOARD_E1003
  const uint8_t byte = static_cast<uint8_t>(((level & 0x0F) << 4) | (level & 0x0F));
#else
  const uint8_t byte = static_cast<uint8_t>((level & 3) * 0x55);
#endif
  std::memset(buf, byte, BOARD_FRAME_BYTES);
}

void page_pixel(uint8_t *buf, int x, int y, uint8_t level) { set_buffer_pixel(buf, x, y, level); }

uint8_t screen_level(int gray) {
  return static_cast<uint8_t>((gray * BOARD_WHITE_LEVEL + 127) / 255);
}

void fill_rect(uint8_t *buf, int x, int y, int w, int h, uint8_t level) {
  for (int yy = y; yy < y + h; yy++) {
    for (int xx = x; xx < x + w; xx++) {
      page_pixel(buf, xx, yy, level);
    }
  }
}

void fill_circle(uint8_t *buf, int cx, int cy, int radius, uint8_t level) {
  if (radius <= 0) {
    return;
  }
  const int r2 = radius * radius;
  for (int dy = -radius; dy <= radius; dy++) {
    for (int dx = -radius; dx <= radius; dx++) {
      if (dx * dx + dy * dy <= r2) {
        page_pixel(buf, cx + dx, cy + dy, level);
      }
    }
  }
}

void fill_rounded_rect(uint8_t *buf, int x, int y, int w, int h, int radius, uint8_t level) {
  if (w <= 0 || h <= 0) {
    return;
  }
  radius = std::min(radius, std::min(w, h) / 2);
  if (radius <= 0) {
    fill_rect(buf, x, y, w, h, level);
    return;
  }
  for (int yy = 0; yy < h; yy++) {
    int first = x;
    int last = x + w - 1;
    if (yy < radius || yy >= h - radius) {
      const float center_y = yy < radius ? static_cast<float>(y + radius)
                                         : static_cast<float>(y + h - radius);
      const float dy = static_cast<float>(y + yy) + 0.5f - center_y;
      const float inside = static_cast<float>(radius * radius) - dy * dy;
      if (inside < 0.0f) {
        continue;
      }
      const float reach = std::sqrt(inside);
      const float center_x = static_cast<float>(x + radius);
      first = static_cast<int>(std::ceil(center_x - reach - 0.5f));
      last = static_cast<int>(std::floor(center_x + w - 2.0f * radius + reach - 0.5f));
      first = std::max(first, x);
      last = std::min(last, x + w - 1);
    }
    if (last >= first) {
      fill_rect(buf, first, y + yy, last - first + 1, 1, level);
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

int font_text_width(const PbFont &font, const std::string &text, int tracking = 0) {
  int width = 0;
  bool first = true;
  for (unsigned char code : text) {
    const PbFontGlyph *glyph = font_glyph(font, code);
    if (glyph == nullptr) {
      continue;
    }
    if (!first) {
      width += tracking;
    }
    width += glyph->advance;
    first = false;
  }
  return width;
}

std::string ellipsize_text(const PbFont &font, const std::string &text, int max_width) {
  if (font_text_width(font, text) <= max_width) {
    return text;
  }
  const std::string dots = "...";
  const int dots_width = font_text_width(font, dots);
  if (dots_width > max_width) {
    return "";
  }
  std::string out;
  int width = 0;
  for (unsigned char code : text) {
    const PbFontGlyph *glyph = font_glyph(font, code);
    if (glyph == nullptr) {
      continue;
    }
    if (width + glyph->advance + dots_width > max_width) {
      break;
    }
    out.push_back(static_cast<char>(code));
    width += glyph->advance;
  }
  return out + dots;
}

void draw_font_text(uint8_t *buf, const PbFont &font, int x, int baseline, const std::string &text,
                    int tracking = 0, uint8_t ink_level = 0, bool on_dark = false) {
  int pen = x;
  bool first = true;
  for (unsigned char code : text) {
    const PbFontGlyph *glyph = font_glyph(font, code);
    if (glyph == nullptr) {
      continue;
    }
    if (!first) {
      pen += tracking;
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
        uint8_t level = 0;
        if (on_dark) {
          level = static_cast<uint8_t>((alpha * BOARD_WHITE_LEVEL + 1) / 3);
        } else {
          const int span = BOARD_WHITE_LEVEL - ink_level;
          level = static_cast<uint8_t>(BOARD_WHITE_LEVEL - (alpha * span + 1) / 3);
        }
        page_pixel(buf, pen + glyph->left + col, baseline - glyph->top + row, level);
      }
    }
    pen += glyph->advance;
    first = false;
  }
}

void draw_font_centered(uint8_t *buf, const PbFont &font, int center_x, int baseline,
                        const std::string &text, int tracking = 0, uint8_t ink_level = 0,
                        bool on_dark = false) {
  draw_font_text(buf, font, center_x - font_text_width(font, text, tracking) / 2, baseline, text,
                 tracking, ink_level, on_dark);
}

void draw_font_right(uint8_t *buf, const PbFont &font, int right_x, int baseline,
                     const std::string &text, int tracking = 0, uint8_t ink_level = 0,
                     bool on_dark = false) {
  draw_font_text(buf, font, right_x - font_text_width(font, text, tracking), baseline, text,
                 tracking, ink_level, on_dark);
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
        if (y + font.ascent > BOARD_HEIGHT - ui_px(4)) {
          return;
        }
        int used = 0;
        size_t fit = 0;
        while (fit < line.size()) {
          const PbFontGlyph *glyph = font_glyph(font, static_cast<unsigned char>(line[fit]));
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

void draw_logo_left(uint8_t *buf, int x, int y, int height, const PbFont &wordmark) {
  const int mark_width = static_cast<int>(height * 64.0f / 48.0f + 0.5f);
  const int gap = static_cast<int>(height * 16.66f / 48.0f + 0.5f);
  draw_logo_mark(buf, x, y, height);
  draw_font_text(buf, wordmark, x + mark_width + gap,
                 y + static_cast<int>(height * 0.80f + 0.5f), "paperboy");
}

void draw_logo_lockup(uint8_t *buf, int center_x, int y, int height, const PbFont &wordmark) {
  const int mark_width = static_cast<int>(height * 64.0f / 48.0f + 0.5f);
  const int gap = static_cast<int>(height * 16.66f / 48.0f + 0.5f);
  const int word_width = font_text_width(wordmark, "paperboy");
  const int x = center_x - (mark_width + gap + word_width) / 2;
  draw_logo_left(buf, x, y, height, wordmark);
}

// Onboarding setup screens: Wi-Fi, Paperboy address and pairing code share one
// layout. Sticky and E1001 use the 800 x 480 base; E1003 scales every length
// by 2.5 and spreads the extra height over the layout.
int setup_extra() { return std::max(0, BOARD_HEIGHT - ui_px(480)); }

int setup_title_baseline() { return ui_px(140) + setup_extra() * 12 / 100; }

void draw_setup_header(uint8_t *buf) {
  const int margin = ui_px(40);
  const int right = BOARD_WIDTH - margin;
  const int top = ui_px(20);
  draw_logo_left(buf, margin, top, ui_px(46), pb_font_setup_wordmark);
  draw_font_right(buf, pb_font_setup_version, right, top + ui_px(32),
                  std::string("v") + PAPERBOY_FW_VERSION, 0, screen_level(85));
  fill_rect(buf, margin, ui_px(86), right - margin, std::max(1, ui_px(1)),
            screen_level(170));
}

void draw_setup_title(uint8_t *buf, const std::string &text) {
  draw_font_text(buf, pb_font_setup_title, ui_px(40), setup_title_baseline(), text);
}

void draw_setup_web_code(uint8_t *buf, const std::string &web_code) {
  if (web_code.empty()) {
    return;
  }
  const std::string label = "WEB CODE " + web_code;
  draw_font_right(buf, pb_font_setup_footer, BOARD_WIDTH - ui_px(40), setup_title_baseline(), label,
                  std::max(1, ui_px(1)), screen_level(85));
}

void draw_setup_label(uint8_t *buf, int x, int baseline, const std::string &text) {
  draw_font_text(buf, pb_font_setup_label, x, baseline, text, std::max(1, ui_px(1)),
                 screen_level(85));
}

void draw_setup_badge(uint8_t *buf, int cx, int cy, const std::string &label) {
  fill_circle(buf, cx, cy, ui_px(17), 0);
  const int baseline = cy + static_cast<int>(std::lround(ui_px(20) * 0.325f));
  draw_font_centered(buf, pb_font_setup_badge, cx, baseline, label, 0, 0, true);
}

void draw_setup_card(uint8_t *buf, int x0, int y0, int x1, int y1, int radius,
                     const PbFont &font, const std::string &text, int pad_left,
                     int baseline_offset, int tracking = 0) {
  fill_rounded_rect(buf, x0, y0, x1 - x0, y1 - y0, radius, 0);
  const int baseline = y0 + (y1 - y0) / 2 + baseline_offset;
  if (pad_left < 0) {
    draw_font_centered(buf, font, (x0 + x1) / 2, baseline, text, tracking, 0, true);
  } else {
    draw_font_text(buf, font, x0 + pad_left, baseline, text, tracking, 0, true);
  }
}

void draw_setup_footer(uint8_t *buf, const std::string &hint, const std::string &mac, bool slow) {
  const int margin = ui_px(40);
  const int right = BOARD_WIDTH - margin;
  const uint8_t ink = screen_level(85);
  fill_rect(buf, margin, BOARD_HEIGHT - ui_px(60), right - margin, std::max(1, ui_px(1)),
            screen_level(170));
  const int baseline = BOARD_HEIGHT - ui_px(31);
  draw_font_text(buf, pb_font_setup_footer, margin, baseline,
                 slow ? "RETRYING IN 5 MINUTES" : hint, std::max(1, ui_px(1)), ink);
  const std::string label = "MAC " + mac;
  draw_font_text(buf, pb_font_setup_mac, right - font_text_width(pb_font_setup_mac, label), baseline,
                 label, 0, ink);
}

void draw_setup_wifi(uint8_t *buf, const std::string &hotspot, const std::string &address,
                     const std::string &web_code, const std::string &mac, bool slow) {
  const int margin = ui_px(40);
  const int right = BOARD_WIDTH - margin;
  const int extra = setup_extra();
  draw_setup_header(buf);
  draw_setup_title(buf, "Connect Wi-Fi");
  draw_setup_web_code(buf, web_code);
  const int r1 = extra * 22 / 100;
  draw_setup_badge(buf, ui_px(56), ui_px(193) + r1, "1");
  draw_setup_label(buf, ui_px(92), ui_px(198) + r1, "JOIN THIS WI-FI NETWORK");
  draw_setup_card(buf, ui_px(92), ui_px(214) + r1, right, ui_px(282) + r1, ui_px(12),
                  pb_font_setup_value, hotspot, ui_px(28),
                  static_cast<int>(std::lround(ui_px(36) * 0.345f)));
  const int r2 = extra * 45 / 100;
  draw_setup_badge(buf, ui_px(56), ui_px(323) + r2, "2");
  draw_setup_label(buf, ui_px(92), ui_px(328) + r2, "OPEN THIS ADDRESS IN YOUR BROWSER");
  draw_setup_card(buf, ui_px(92), ui_px(344) + r2, right, ui_px(412) + r2, ui_px(12),
                  pb_font_setup_value, address, ui_px(28),
                  static_cast<int>(std::lround(ui_px(36) * 0.345f)));
  draw_setup_footer(buf, "SETUP HOTSPOT", mac, slow);
}

void draw_setup_url(uint8_t *buf, const std::string &address, const std::string &ssid,
                    const std::string &web_code, const std::string &mac, bool slow) {
  const int margin = ui_px(40);
  const int right = BOARD_WIDTH - margin;
  const int extra = setup_extra();
  const int off = extra * 18 / 100;
  draw_setup_header(buf);
  draw_setup_title(buf, "Set Paperboy address");
  draw_setup_web_code(buf, web_code);
  draw_setup_label(buf, margin, ui_px(202) + off, "OPEN THIS ADDRESS IN YOUR BROWSER");
  draw_setup_card(buf, margin, ui_px(220) + off, right, ui_px(318) + off, ui_px(14),
                  pb_font_setup_address, address, ui_px(32),
                  static_cast<int>(std::lround(ui_px(44) * 0.345f)));
  const int sy = ui_px(354) + extra * 26 / 100;
  fill_circle(buf, margin + ui_px(10), sy + ui_px(7), ui_px(7), 0);
  const int text_x = margin + ui_px(28);
  const std::string status =
      ellipsize_text(pb_font_setup_body, "Wi-Fi connected: " + ssid, right - text_x);
  draw_font_text(buf, pb_font_setup_body, text_x, sy + ui_px(14), status);
  draw_setup_footer(buf, "DEVICE WEB UI", mac, slow);
}

void draw_setup_pairing(uint8_t *buf, const std::string &code, const std::string &web_code,
                        const std::string &mac, bool slow) {
  const int margin = ui_px(40);
  const int right = BOARD_WIDTH - margin;
  const int extra = setup_extra();
  const int off = extra * 18 / 100;
  draw_setup_header(buf);
  draw_setup_title(buf, "Pair this display");
  draw_setup_web_code(buf, web_code);
  draw_setup_label(buf, margin, ui_px(198) + off, "ENTER THIS CODE IN PAPERBOY");
  draw_setup_card(buf, margin, ui_px(216) + off, right, ui_px(358) + off, ui_px(16),
                  pb_font_setup_code, code, -1,
                  static_cast<int>(std::lround(ui_px(108) * 0.345f)), ui_px(6));
  draw_font_text(buf, pb_font_setup_body, margin, ui_px(394) + extra * 26 / 100,
                 "Open this display in Paperboy and press Pair.");
  draw_setup_footer(buf, "CODE VALID FOR 10 MINUTES", mac, slow);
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

bool display_ready() { return g_panel_ready && g_panel_buf != nullptr && g_work_buf != nullptr; }

bool display_init() {
  reset_overlay_partial_state();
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
#if !PAPERBOY_BOARD_E1003
  if (g_mono_buf == nullptr) {
    g_mono_buf = static_cast<uint8_t *>(heap_caps_malloc(BOARD_MONO_BYTES, MALLOC_CAP_SPIRAM | MALLOC_CAP_8BIT));
    if (g_mono_buf == nullptr) {
      ESP_LOGE(TAG, "mono buffer allocation in PSRAM failed");
      return false;
    }
  }
#endif
  std::memset(g_panel_buf, 0xFF, BOARD_FRAME_BYTES);
  std::memset(g_work_buf, 0xFF, BOARD_FRAME_BYTES);
#if !PAPERBOY_BOARD_E1003
  std::memset(g_mono_buf, 0xFF, BOARD_MONO_BYTES);
#endif

  if (g_panel_ready) {
    return true;
  }
  if (panel_has_settings()) {
    panel_apply_settings(panel_settings_load());
  }
  const uint32_t panel_start = pb_millis();
  if (!panel_init()) {
    return false;
  }
  pb_time_part("boot-panel", panel_start);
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
#if PAPERBOY_BOARD_E1003
  if (!panel_paint_gray16(g_panel_buf)) {
    return false;
  }
#else
  if (!panel_paint_gray4(g_panel_buf)) {
    return false;
  }
#endif
  g_overlay.partials = 0;
  g_overlay.full_ready = false;
  g_overlay.dirty_valid = false;
  g_last_mono_overlay = false;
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
  const int rotation = normalize_rotation(total_rotation);
#if PAPERBOY_BOARD_E1003
  // Rotation 0 and 180 write every packed byte directly, without the white
  // clear, a per-pixel rotation switch or a read-modify-write. The width is
  // even, so each pair of page pixels fills one byte of the panel buffer.
  if (rotation == 0) {
    uint8_t high = 0;
    const bool ok = qoi_decode(data, len, width, height, [&](int x, int y, uint8_t r, uint8_t g, uint8_t b) {
      const uint8_t level = qoi_panel_level(r, g, b);
      if ((x & 1) == 0) {
        high = static_cast<uint8_t>(level << 4);
      } else {
        g_panel_buf[static_cast<size_t>(y) * BOARD_FRAME_STRIDE + (x >> 1)] =
            static_cast<uint8_t>(high | level);
      }
    });
    return ok ? DecodeResult::Ok : DecodeResult::NotQoi;
  }
  if (rotation == 180) {
    uint8_t low = 0;
    const bool ok = qoi_decode(data, len, width, height, [&](int x, int y, uint8_t r, uint8_t g, uint8_t b) {
      const uint8_t level = qoi_panel_level(r, g, b);
      if ((x & 1) == 0) {
        low = level;
      } else {
        const size_t row = static_cast<size_t>(BOARD_HEIGHT - 1 - y);
        const size_t byte = static_cast<size_t>(BOARD_FRAME_STRIDE - 1 - (x >> 1));
        g_panel_buf[row * BOARD_FRAME_STRIDE + byte] =
            static_cast<uint8_t>((level << 4) | low);
      }
    });
    return ok ? DecodeResult::Ok : DecodeResult::NotQoi;
  }
#endif
  std::memset(g_panel_buf, 0xFF, BOARD_FRAME_BYTES);
  if (!qoi_decode(data, len, width, height, [&](int x, int y, uint8_t r, uint8_t g, uint8_t b) {
        const uint8_t level = qoi_panel_level(r, g, b);
        set_rotated_pixel(x, y, expected_w, expected_h, rotation, level);
      })) {
    return DecodeResult::NotQoi;
  }
  return DecodeResult::Ok;
}

DecodeResult display_decode_qoi_overlay(const uint8_t *data, size_t len, int total_rotation) {
#if PAPERBOY_BOARD_E1003
  return display_decode_qoi(data, len, total_rotation);
#else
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
  g_overlay.dirty_valid = false;
  const int rotation = normalize_rotation(total_rotation);
  if (!qoi_decode(data, len, width, height, [&](int x, int y, uint8_t r, uint8_t g, uint8_t b) {
        int dx = 0, dy = 0;
        map_rotated(x, y, expected_w, expected_h, rotation, dx, dy);
        set_mono_pixel(g_mono_buf, dx, dy, qoi_dither_white(r, g, b, x, y));
      })) {
    return DecodeResult::NotQoi;
  }
  return DecodeResult::Ok;
#endif
}

DecodeResult display_decode_qoi_patch(const uint8_t *data, size_t len, int total_rotation, int x, int y,
                                      int width, int height) {
  if (!display_ready() || data == nullptr) {
    return DecodeResult::NotQoi;
  }
#if !PAPERBOY_BOARD_E1003
  if (g_mono_buf == nullptr) {
    return DecodeResult::NotQoi;
  }
#endif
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
#if PAPERBOY_BOARD_E1003
        // Opaque write, including white, into the persistent gray16 buffer.
        set_panel_pixel(g_panel_buf, dx, dy, qoi_panel_level(r, g, b));
#else
        set_mono_pixel(g_mono_buf, dx, dy, qoi_dither_white(r, g, b, page_x, page_y));
#endif
      });
  if (!ok) {
    return DecodeResult::NotQoi;
  }
  include_overlay_dirty_rect(x, y, width, height, expected_w, expected_h, rotation);
  return DecodeResult::Ok;
}

bool display_paint_overlay_full() {
  if (!display_ready()) {
    return false;
  }
#if PAPERBOY_BOARD_E1003
  return display_paint_panel();
#else
  if (g_mono_buf == nullptr) {
    return false;
  }
  if (!panel_paint_mono_full(g_mono_buf)) {
    return false;
  }
  g_overlay.partials = 0;
  g_overlay.full_ready = true;
  g_overlay.dirty_valid = false;
  g_last_mono_overlay = true;
  return true;
#endif
}

bool display_paint_overlay_partial() {
  if (!display_ready()) {
    return false;
  }
#if PAPERBOY_BOARD_E1003
  if (g_overlay.partials >= BOARD_PARTIAL_LIMIT) {
    ESP_LOGI(TAG, "gray16 full refresh after %d partial updates", g_overlay.partials);
    return display_paint_overlay_full();
  }
#else
  if (g_mono_buf == nullptr) {
    return false;
  }
  if (!g_overlay.full_ready || g_overlay.partials >= BOARD_PARTIAL_LIMIT) {
    ESP_LOGI(TAG, "mono full refresh after %d partial updates", g_overlay.partials);
    return display_paint_overlay_full();
  }
#endif
  if (!g_overlay.dirty_valid || g_overlay.dirty_w <= 0 || g_overlay.dirty_h <= 0) {
    ESP_LOGW(TAG, "partial update without a decoded patch");
    return false;
  }
#if PAPERBOY_BOARD_E1003
  if (!panel_paint_gray16_rect(g_panel_buf, g_overlay.dirty_x, g_overlay.dirty_y, g_overlay.dirty_w,
                               g_overlay.dirty_h)) {
    return false;
  }
#else
  // The component aligns x to 8-pixel bounds and builds the native buffer
  // from a source window that starts at bit 0. Expand the dirty rectangle to
  // the same byte-aligned bounds and crop the real mono pixels, so the margins
  // keep the current overlay instead of being filled white.
  const int x0 = std::max(0, (g_overlay.dirty_x / 8) * 8);
  const int x1 = std::min(BOARD_WIDTH, ((g_overlay.dirty_x + g_overlay.dirty_w + 7) / 8) * 8);
  const int y0 = std::max(0, g_overlay.dirty_y);
  const int y1 = std::min(BOARD_HEIGHT, g_overlay.dirty_y + g_overlay.dirty_h);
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
#endif
  g_overlay.partials++;
  g_overlay.dirty_valid = false;
#if PAPERBOY_BOARD_E1003
  g_last_mono_overlay = false;
#else
  g_last_mono_overlay = true;
#endif
  return true;
}

bool display_show_splash() {
  if (!display_ready() || g_work_buf == nullptr) {
    return false;
  }
  fill_page(g_work_buf, BOARD_WHITE_LEVEL);
  const int y = (BOARD_HEIGHT - ui_px(200)) / 2;
  draw_logo_lockup(g_work_buf, BOARD_WIDTH / 2, y, ui_px(132), pb_font_wordmark_large);
  draw_font_centered(g_work_buf, pb_font_version_large, BOARD_WIDTH / 2, y + ui_px(195),
                     std::string("v") + PAPERBOY_FW_VERSION);
  return paint_status_screen();
}

bool display_show_setup(const std::string &text) {
  if (!display_ready() || g_work_buf == nullptr) {
    return false;
  }
  fill_page(g_work_buf, BOARD_WHITE_LEVEL);
  draw_logo_lockup(g_work_buf, BOARD_WIDTH / 2, ui_px(16), ui_px(56), pb_font_wordmark_small);
  draw_font_right(g_work_buf, pb_font_version_small, BOARD_WIDTH - ui_px(24), ui_px(48),
                  std::string("v") + PAPERBOY_FW_VERSION);
  draw_wrapped_font_text(g_work_buf, pb_font_setup, ui_px(24), ui_px(96),
                         BOARD_WIDTH - 2 * ui_px(24), ui_px(32), text);
  return paint_status_screen();
}

bool display_show_setup_wifi(const std::string &hotspot, const std::string &address,
                             const std::string &web_code, const std::string &mac, bool slow) {
  if (!display_ready() || g_work_buf == nullptr) {
    return false;
  }
  fill_page(g_work_buf, BOARD_WHITE_LEVEL);
  draw_setup_wifi(g_work_buf, hotspot, address, web_code, mac, slow);
  return paint_status_screen();
}

bool display_show_setup_url(const std::string &address, const std::string &ssid,
                            const std::string &web_code, const std::string &mac, bool slow) {
  if (!display_ready() || g_work_buf == nullptr) {
    return false;
  }
  fill_page(g_work_buf, BOARD_WHITE_LEVEL);
  draw_setup_url(g_work_buf, address, ssid, web_code, mac, slow);
  return paint_status_screen();
}

bool display_show_setup_pairing(const std::string &code, const std::string &web_code,
                                const std::string &mac, bool slow) {
  if (!display_ready() || g_work_buf == nullptr) {
    return false;
  }
  fill_page(g_work_buf, BOARD_WHITE_LEVEL);
  draw_setup_pairing(g_work_buf, code, web_code, mac, slow);
  return paint_status_screen();
}

bool display_show_update(const std::string &version) {
  if (!display_ready() || g_work_buf == nullptr) {
    return false;
  }
  fill_page(g_work_buf, BOARD_WHITE_LEVEL);
  const int y = (BOARD_HEIGHT - ui_px(280)) / 2;
  draw_logo_lockup(g_work_buf, BOARD_WIDTH / 2, y, ui_px(132), pb_font_wordmark_large);
  draw_font_centered(g_work_buf, pb_font_version_large, BOARD_WIDTH / 2, y + ui_px(195),
                     std::string("v") + version);
  draw_font_centered(g_work_buf, pb_font_setup, BOARD_WIDTH / 2,
                     y + ui_px(235) + pb_font_setup.ascent, "Installing update...");
  draw_font_centered(g_work_buf, pb_font_setup, BOARD_WIDTH / 2,
                     y + ui_px(235) + pb_font_setup.ascent + ui_px(32), "Do not power off");
  return paint_status_screen();
}

bool display_run_selftest() {
  if (!display_ready() || g_work_buf == nullptr) {
    return false;
  }
#if PAPERBOY_BOARD_E1003
  // Pass 1: 16 vertical tone bars, black (0) to white (15), with labels.
  fill_page(g_work_buf, BOARD_WHITE_LEVEL);
  draw_text_line(g_work_buf, 48, 32, "PAPERBOY IDF SELFTEST 1 - 16 LEVEL RAMP", 4, 0);
  const int bar_w = BOARD_WIDTH / 16;
  for (int i = 0; i < 16; i++) {
    fill_rect(g_work_buf, i * bar_w, 180, bar_w, 1024, static_cast<uint8_t>(i));
    char label[8];
    std::snprintf(label, sizeof(label), "%d", i);
    const int label_w = static_cast<int>(std::strlen(label)) * 6 * 2;
    draw_text_line(g_work_buf, i * bar_w + (bar_w - label_w) / 2, 138, label, 2, 0);
  }
  draw_text_line(g_work_buf, 48, 1260, "0 BLACK  ..  7 MID  ..  15 WHITE", 3, 0);
  rotate_page_buffer_to_panel(g_work_buf, BOARD_COMPILED_ROTATION);
  ESP_LOGI(TAG, "selftest pass 1: 16-level ramp");
  bool ok = display_paint_panel();
  if (ok) {
    pb_clear_shown();
  }
  vTaskDelay(pdMS_TO_TICKS(2000));

  // Pass 2: 16 gray blocks, repeated ramp stripes, checker patch and a white
  // block to expose migration/ghosting from pass 1.
  fill_page(g_work_buf, BOARD_WHITE_LEVEL);
  draw_text_line(g_work_buf, 48, 32, "PAPERBOY IDF SELFTEST 2 - GRAY / GHOST", 4, 0);
  for (int i = 0; i < 16; i++) {
    fill_rect(g_work_buf, 64 + i * 108, 120, 108, 160, static_cast<uint8_t>(i));
  }
  for (int stripe = 0; stripe < 32; stripe++) {
    fill_rect(g_work_buf, 64 + stripe * 54, 320, 54, 140, static_cast<uint8_t>(stripe % 16));
  }
  for (int y = 520; y < 760; y += 8) {
    for (int x = 64; x < 760; x += 8) {
      const bool ink = (((x / 8) + (y / 8)) & 1) == 0;
      fill_rect(g_work_buf, x, y, 8, 8, ink ? 0 : BOARD_WHITE_LEVEL);
    }
  }
  fill_rect(g_work_buf, 900, 520, 800, 260, BOARD_WHITE_LEVEL);
  fill_rect(g_work_buf, 900, 520, 800, 4, 0);
  fill_rect(g_work_buf, 900, 520, 4, 260, 0);
  fill_rect(g_work_buf, 900, 776, 800, 4, 0);
  fill_rect(g_work_buf, 1696, 520, 4, 260, 0);
  rotate_page_buffer_to_panel(g_work_buf, BOARD_COMPILED_ROTATION);
  ESP_LOGI(TAG, "selftest pass 2: 16-level blocks and ghost pattern");
  ok = display_paint_panel() && ok;
  if (ok) {
    pb_clear_shown();
  }
  vTaskDelay(pdMS_TO_TICKS(2000));

  // Pass 3: partial rectangle refresh from the persistent framebuffer. GC16 is
  // the default partial policy; DU is explicit for a binary fast patch. The
  // E1003 compiled rotation is 0, so framebuffer coordinates match the glass.
  fill_rect(g_panel_buf, 900, 900, 400, 200, 0);
  draw_text_line(g_panel_buf, 924, 960, "PARTIAL GC16", 4, BOARD_WHITE_LEVEL);
  ESP_LOGI(TAG, "selftest pass 3: partial GC16 rectangle");
  const bool partial_gc16 = panel_paint_gray16_rect(g_panel_buf, 900, 900, 400, 200);
  ok = ok && partial_gc16;
  vTaskDelay(pdMS_TO_TICKS(2000));

  fill_rect(g_panel_buf, 250, 900, 300, 200, 0);
  fill_rect(g_panel_buf, 258, 908, 284, 184, BOARD_WHITE_LEVEL);
  draw_text_line(g_panel_buf, 278, 960, "DU BIN", 4, 0);
  ESP_LOGI(TAG, "selftest pass 3b: partial DU rectangle");
  const bool partial_du = panel_paint_gray16_rect_du(g_panel_buf, 250, 900, 300, 200);
  ok = ok && partial_du;
  vTaskDelay(pdMS_TO_TICKS(2000));
  ESP_LOGI(TAG, "selftest %s", ok ? "done" : "failed");
  return ok;
#else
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
#if PAPERBOY_BOARD_E1001
  // Pass 3: a full 1 bpp overlay baseline, then one partial mono rectangle
  // update. Both use the mono waveform settings; the partial uses the OTP
  // partial waveform of the UC8179.
  std::memset(g_mono_buf, 0xFF, BOARD_MONO_BYTES);
  for (int y = 0; y < BOARD_HEIGHT; y++) {
    for (int x = 0; x < BOARD_WIDTH; x++) {
      const bool border = x < 24 || x >= BOARD_WIDTH - 24 || y < 24 || y >= BOARD_HEIGHT - 24;
      const bool checker = (((x / 16) + (y / 16)) & 1) == 0;
      if (border || checker) {
        set_mono_pixel(g_mono_buf, x, y, false);
      }
    }
  }
  ESP_LOGI(TAG, "selftest pass 3: full mono overlay");
  bool mono_ok = panel_paint_mono_full(g_mono_buf);
  ok = ok && mono_ok;
  if (ok) {
    pb_clear_shown();
  }
  vTaskDelay(pdMS_TO_TICKS(2000));

  constexpr int kPartialX = 256;
  constexpr int kPartialY = 120;
  constexpr int kPartialW = 288;
  constexpr int kPartialH = 240;
  for (int y = kPartialY; y < kPartialY + kPartialH; y++) {
    for (int x = kPartialX; x < kPartialX + kPartialW; x++) {
      const bool white = (((x - kPartialX) / 24) + ((y - kPartialY) / 24)) % 2 == 0;
      set_mono_pixel(g_mono_buf, x, y, white);
    }
  }
  const int row_bytes = kPartialW / 8;
  const size_t crop_len = static_cast<size_t>(row_bytes) * kPartialH;
  uint8_t *crop = static_cast<uint8_t *>(heap_caps_malloc(crop_len, MALLOC_CAP_SPIRAM | MALLOC_CAP_8BIT));
  if (crop == nullptr) {
    crop = static_cast<uint8_t *>(heap_caps_malloc(crop_len, MALLOC_CAP_INTERNAL | MALLOC_CAP_8BIT));
  }
  if (crop == nullptr) {
    ESP_LOGE(TAG, "selftest partial crop allocation failed");
    ok = false;
  } else {
    for (int row = 0; row < kPartialH; row++) {
      std::memcpy(crop + static_cast<size_t>(row) * row_bytes,
                  g_mono_buf + static_cast<size_t>(kPartialY + row) * BOARD_MONO_STRIDE +
                      kPartialX / 8,
                  row_bytes);
    }
    ESP_LOGI(TAG, "selftest pass 3b: partial mono rectangle");
    const bool partial_ok =
        panel_paint_mono_partial(crop, row_bytes, kPartialX, kPartialY, kPartialW, kPartialH);
    ok = ok && partial_ok;
    heap_caps_free(crop);
  }
  vTaskDelay(pdMS_TO_TICKS(2000));
#endif
  ESP_LOGI(TAG, "selftest %s", ok ? "done" : "failed");
  return ok;
#endif
}

bool display_panel_settings_supported() { return panel_has_settings(); }

PanelSettings display_panel_settings() { return panel_settings_load(); }

bool display_save_panel_settings(const PanelSettings &settings) {
  if (!panel_has_settings()) {
    return false;
  }
  if (!panel_settings_save(settings)) {
    return false;
  }
  g_settings_repaint_pending.store(true);
  return true;
}

bool display_set_panel_settings(const PanelSettings &settings) {
  if (!panel_has_settings()) {
    return false;
  }
  const PanelSettings current = panel_settings_load();
  if (current.invert_colors == settings.invert_colors &&
      current.gray4_lut_mode == settings.gray4_lut_mode &&
      current.mono_lut_mode == settings.mono_lut_mode) {
    return false;
  }
  if (!panel_settings_save(settings)) {
    return false;
  }
  g_settings_repaint_pending.store(true);
  if (!panel_apply_settings(settings)) {
    ESP_LOGE(TAG, "panel settings apply failed");
    return false;
  }
  return true;
}

void display_clear_pending_settings_repaint() { g_settings_repaint_pending.store(false); }

bool display_pending_settings_repaint() { return g_settings_repaint_pending.load(); }

bool display_apply_settings_and_repaint() {
  g_settings_repaint_pending.store(false);
  if (!display_ready()) {
    return false;
  }
  if (panel_has_settings()) {
    if (!panel_apply_settings(panel_settings_load())) {
      ESP_LOGE(TAG, "panel settings apply failed");
      return false;
    }
  }
  bool ok = false;
#if PAPERBOY_BOARD_E1003
  ok = display_paint_panel();
#else
  if (g_last_mono_overlay && g_mono_buf != nullptr) {
    ok = display_paint_overlay_full();
  } else {
    ok = display_paint_panel();
  }
#endif
  if (!ok) {
    ESP_LOGE(TAG, "panel settings repaint failed");
  }
  return ok;
}
