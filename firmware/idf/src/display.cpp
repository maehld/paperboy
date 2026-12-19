#include "display.h"

#include <algorithm>
#include <cmath>
#include <cstring>
#include <vector>

#include <driver/gpio.h>
#include <driver/spi_master.h>
#include <esp_heap_caps.h>
#include <esp_log.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>

#include "board.h"
#include "epaper_panel.h"
#include "font5x7.h"
#include "proto.h"

namespace {

constexpr const char *TAG = "display";

seeed_epaper_panel_handle_t g_panel = nullptr;
spi_device_handle_t g_spi = nullptr;
bool g_spi_bus_initialized = false;
uint8_t *g_panel_buf = nullptr;
uint8_t *g_work_buf = nullptr;
uint8_t *g_mono_buf = nullptr;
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

inline bool mono_pixel_white(const uint8_t *mono, int x, int y) {
  const size_t index = static_cast<size_t>(y) * BOARD_MONO_STRIDE + (x >> 3);
  return (mono[index] & static_cast<uint8_t>(0x80U >> (x & 7))) != 0;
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

int qoi_level(uint8_t r, uint8_t g, uint8_t b) {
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

int qoi_slot(uint32_t r, uint32_t g, uint32_t b, uint32_t a) {
  return static_cast<int>((r * 3 + g * 5 + b * 7 + a * 11) % 64);
}

inline bool dither_white(uint8_t r, uint8_t g, uint8_t b, int page_x, int page_y) {
  const int level = qoi_level(r, g, b);
  const int cell = ((page_y & 1) << 1) | (page_x & 1);
  const bool black = level == 0 || (level == 1 && cell != 3) || (level == 2 && cell == 0);
  return !black;
}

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

template <typename PixelFn>
DecodeResult qoi_decode_body(const uint8_t *data, size_t len, uint32_t width, uint32_t height, PixelFn &&pixel) {
  uint8_t index[64][4];
  std::memset(index, 0, sizeof(index));
  uint8_t r = 0, g = 0, b = 0, a = 255;
  const uint8_t *p = data;
  const size_t size = len;
  const size_t total = static_cast<size_t>(width) * height;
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
      emit();
    } else if (byte == 0xff) {
      if (i + 4 >= size) {
        return DecodeResult::NotQoi;
      }
      r = p[i + 1];
      g = p[i + 2];
      b = p[i + 3];
      a = p[i + 4];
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
      if (i + 1 >= size) {
        return DecodeResult::NotQoi;
      }
      const int dg = (byte & 0x3f) - 32;
      r = static_cast<uint8_t>(r + dg - 8 + ((p[i + 1] >> 4) & 0x0f));
      g = static_cast<uint8_t>(g + dg);
      b = static_cast<uint8_t>(b + dg - 8 + (p[i + 1] & 0x0f));
      i += 2;
      emit();
    } else {
      const size_t run = (byte & 0x3f) + 1;
      i++;
      for (size_t k = 0; k < run && n < total; k++) {
        emit();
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

bool cluster_panel(const char *reason) {
  ESP_LOGE(TAG, "%s", reason);
  return false;
}

}  // namespace

uint8_t *display_panel_buffer() { return g_panel_buf; }
bool display_ready() { return g_panel != nullptr && g_panel_buf != nullptr; }

bool display_init() {
  reset_mono_partial_state();
  if (g_panel != nullptr && g_panel_buf != nullptr) {
    return true;
  }
  if (g_panel_buf == nullptr) {
    g_panel_buf = static_cast<uint8_t *>(heap_caps_malloc(BOARD_FRAME_BYTES, MALLOC_CAP_SPIRAM | MALLOC_CAP_8BIT));
    if (g_panel_buf == nullptr) {
      return cluster_panel("panel buffer allocation in PSRAM failed");
    }
  }
  ensure_work_buffer();
  if (g_work_buf == nullptr) {
    return cluster_panel("work buffer allocation in PSRAM failed");
  }
  if (g_mono_buf == nullptr) {
    g_mono_buf = static_cast<uint8_t *>(heap_caps_malloc(BOARD_MONO_BYTES, MALLOC_CAP_SPIRAM | MALLOC_CAP_8BIT));
    if (g_mono_buf == nullptr) {
      return cluster_panel("mono buffer allocation in PSRAM failed");
    }
  }
  std::memset(g_panel_buf, 0xFF, BOARD_FRAME_BYTES);
  std::memset(g_work_buf, 0xFF, BOARD_FRAME_BYTES);
  std::memset(g_mono_buf, 0xFF, BOARD_MONO_BYTES);

  esp_err_t err = gpio_set_level(static_cast<gpio_num_t>(PIN_EPD_EN), 1);
  if (err != ESP_OK) {
    return cluster_panel("display power enable failed");
  }
  vTaskDelay(pdMS_TO_TICKS(100));

  spi_bus_config_t bus_config = {};
  bus_config.mosi_io_num = PIN_EPD_MOSI;
  bus_config.miso_io_num = PIN_EPD_MISO;
  bus_config.sclk_io_num = PIN_EPD_CLK;
  bus_config.quadwp_io_num = -1;
  bus_config.quadhd_io_num = -1;
  // Every unused SPI data pin must be -1; GPIO0 is the sensor I2C clock.
  bus_config.data4_io_num = -1;
  bus_config.data5_io_num = -1;
  bus_config.data6_io_num = -1;
  bus_config.data7_io_num = -1;
  bus_config.max_transfer_sz = BOARD_WIDTH * BOARD_HEIGHT / 8;
  err = spi_bus_initialize(static_cast<spi_host_device_t>(EPD_SPI_HOST), &bus_config, SPI_DMA_CH_AUTO);
  if (err != ESP_OK) {
    return cluster_panel("SPI2 init failed");
  }
  g_spi_bus_initialized = true;

  spi_device_interface_config_t dev_config = {};
  dev_config.clock_speed_hz = EPD_SPI_HZ;
  dev_config.mode = 0;
  dev_config.spics_io_num = PIN_EPD_CS;
  dev_config.flags = SPI_DEVICE_HALFDUPLEX | SPI_DEVICE_3WIRE;
  dev_config.queue_size = 4;
  err = spi_bus_add_device(static_cast<spi_host_device_t>(EPD_SPI_HOST), &dev_config, &g_spi);
  if (err != ESP_OK) {
    return cluster_panel("SPI2 add panel device failed");
  }

  seeed_epaper_panel_config_t panel_config = {};
  panel_config.spi_handle = g_spi;
  panel_config.pin_cs = static_cast<gpio_num_t>(PIN_EPD_CS);
  panel_config.pin_dc = static_cast<gpio_num_t>(PIN_EPD_DC);
  panel_config.pin_rst = static_cast<gpio_num_t>(PIN_EPD_RST);
  panel_config.pin_busy = static_cast<gpio_num_t>(PIN_EPD_BUSY);
  panel_config.pin_enable = GPIO_NUM_NC;
  panel_config.busy_timeout_ms = 30000;
  panel_config.reset_low_ms = 20;
  panel_config.reset_high_ms = 10;
  panel_config.busy_level = 0;
  panel_config.busy_level_valid = true;
  panel_config.enable_level = 1;
  panel_config.enable_level_valid = true;
  panel_config.manual_cs = false;
  panel_config.mirror_x = true;
  err = seeed_epaper_new_panel(SEEED_EPAPER_PANEL_SSD1677, &panel_config, &g_panel);
  if (err != ESP_OK) {
    return cluster_panel("e-paper panel init failed");
  }
  seeed_epaper_panel_model_t model = SEEED_EPAPER_PANEL_SSD1677;
  seeed_epaper_panel_get_model(g_panel, &model);
  ESP_LOGI(TAG, "e-paper controller: %s, %dx%d gray4, buffer %u KiB in PSRAM",
           model == SEEED_EPAPER_PANEL_SSD2677 ? "SSD2677" : "SSD1677", BOARD_WIDTH, BOARD_HEIGHT,
           static_cast<unsigned>(BOARD_FRAME_BYTES / 1024));
  if (g_temperature_valid) {
    seeed_epaper_panel_set_external_temperature(g_panel, g_temperature_c);
  }
  return true;
}

void display_set_temperature(float temperature_c) {
  g_temperature_c = temperature_c;
  g_temperature_valid = true;
  if (g_panel != nullptr) {
    seeed_epaper_panel_set_external_temperature(g_panel, temperature_c);
  }
}

void display_sleep() {
  if (g_panel == nullptr) {
    return;
  }
  esp_err_t err = seeed_epaper_panel_sleep(g_panel);
  if (err != ESP_OK) {
    ESP_LOGW(TAG, "panel sleep failed: %s", esp_err_to_name(err));
  }
}

bool display_paint_panel() {
  if (!display_ready()) {
    return false;
  }
  const seeed_epaper_area_t full {0, 0, BOARD_WIDTH, BOARD_HEIGHT};
  esp_err_t err = seeed_epaper_panel_write_bitmap_gray4(g_panel, &full, g_panel_buf, BOARD_FRAME_STRIDE);
  if (err == ESP_OK) {
    err = seeed_epaper_panel_commit(g_panel, &full, SEEED_EPAPER_REFRESH_GRAY4);
  }
  if (err != ESP_OK) {
    ESP_LOGE(TAG, "panel refresh failed: %s", esp_err_to_name(err));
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
  return qoi_decode_body(data, len, width, height,
                         [&](int x, int y, uint8_t r, uint8_t g, uint8_t b) {
                           const uint8_t level = static_cast<uint8_t>(qoi_level(r, g, b));
                           set_rotated_pixel(x, y, expected_w, expected_h, rotation, level);
                         });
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
  return qoi_decode_body(data, len, width, height,
                         [&](int x, int y, uint8_t r, uint8_t g, uint8_t b) {
                           int dx = 0, dy = 0;
                           map_rotated(x, y, expected_w, expected_h, rotation, dx, dy);
                           set_mono_pixel(g_mono_buf, dx, dy, dither_white(r, g, b, x, y));
                         });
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
  const DecodeResult result =
      qoi_decode_body(data, len, qw, qh, [&](int px, int py, uint8_t r, uint8_t g, uint8_t b) {
        const int page_x = x + px;
        const int page_y = y + py;
        int dx = 0, dy = 0;
        map_rotated(page_x, page_y, expected_w, expected_h, rotation, dx, dy);
        set_mono_pixel(g_mono_buf, dx, dy, dither_white(r, g, b, page_x, page_y));
      });
  if (result == DecodeResult::Ok) {
    include_mono_dirty_rect(x, y, width, height, expected_w, expected_h, rotation);
  }
  return result;
}

bool display_paint_mono_full() {
  if (!display_ready() || g_mono_buf == nullptr) {
    return false;
  }
  const seeed_epaper_area_t full {0, 0, BOARD_WIDTH, BOARD_HEIGHT};
  esp_err_t err = seeed_epaper_panel_refresh_area(g_panel, &full, g_mono_buf, BOARD_MONO_STRIDE,
                                                  SEEED_EPAPER_PIXEL_FORMAT_MONO1_MSB, SEEED_EPAPER_REFRESH_FULL);
  if (err != ESP_OK) {
    ESP_LOGE(TAG, "mono panel refresh failed: %s", esp_err_to_name(err));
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
  const seeed_epaper_area_t area {static_cast<uint16_t>(x0), static_cast<uint16_t>(y0),
                                  static_cast<uint16_t>(width), static_cast<uint16_t>(height)};
  esp_err_t err = seeed_epaper_panel_refresh_area(g_panel, &area, crop, row_bytes,
                                                  SEEED_EPAPER_PIXEL_FORMAT_MONO1_MSB, SEEED_EPAPER_REFRESH_PARTIAL);
  heap_caps_free(crop);
  if (err != ESP_OK) {
    ESP_LOGE(TAG, "mono partial refresh failed: %s", esp_err_to_name(err));
    return false;
  }
  g_mono_partials++;
  g_mono_dirty_valid = false;
  return true;
}

DecodeResult display_decode_raw(const uint8_t *data, size_t len, int total_rotation) {
  if (!display_ready() || data == nullptr) {
    return DecodeResult::DoesNotFit;
  }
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
        set_panel_pixel(g_panel_buf, dx, dy, level);
      }
    }
  }
  return DecodeResult::Ok;
}

bool display_show_text(const std::string &text) {
  if (!display_ready() || g_work_buf == nullptr) {
    return false;
  }
  fill_page(g_work_buf, 3);
  int x = 32;
  int y = 32;
  std::string current;
  auto flush_line = [&]() {
    if (y + 7 * 2 > BOARD_HEIGHT - 16) {
      return;
    }
    draw_text_line(g_work_buf, x, y, current, 2, 0);
    y += 9 * 2;
  };
  for (size_t i = 0; i <= text.size(); i++) {
    const char c = i < text.size() ? text[i] : '\n';
    if (c == '\n') {
      flush_line();
      current.clear();
      continue;
    }
    if (current.size() >= 62) {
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
  // Pass 1: four-level vertical color bars.
  fill_page(g_work_buf, 3);
  draw_text_line(g_work_buf, 32, 24, "PAPERBOY IDF SPIKE SELFTEST 1 - COLOR BARS", 2, 0);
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
