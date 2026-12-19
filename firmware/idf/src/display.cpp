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

inline void set_panel_pixel(uint8_t *panel, int dx, int dy, uint8_t level) {
  if (dx < 0 || dy < 0 || dx >= BOARD_WIDTH || dy >= BOARD_HEIGHT) {
    return;
  }
  const size_t index = static_cast<size_t>(dy) * BOARD_FRAME_STRIDE + (dx >> 2);
  const uint8_t shift = static_cast<uint8_t>(6 - ((dx & 3) * 2));
  panel[index] = static_cast<uint8_t>((panel[index] & ~(0x03U << shift)) | ((level & 0x03U) << shift));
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

void ensure_work_buffer() {
  if (g_work_buf == nullptr) {
    g_work_buf = static_cast<uint8_t *>(heap_caps_malloc(BOARD_FRAME_BYTES, MALLOC_CAP_SPIRAM | MALLOC_CAP_8BIT));
  }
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
  std::memset(g_panel_buf, 0xFF, BOARD_FRAME_BYTES);
  std::memset(g_work_buf, 0xFF, BOARD_FRAME_BYTES);

#if BOARD_HAS_EPD_EN
  esp_err_t power_err = gpio_set_level(static_cast<gpio_num_t>(PIN_EPD_EN), 1);
  if (power_err != ESP_OK) {
    return cluster_panel("display power enable failed");
  }
#endif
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
  esp_err_t err = spi_bus_initialize(static_cast<spi_host_device_t>(EPD_SPI_HOST), &bus_config, SPI_DMA_CH_AUTO);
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
  panel_config.mirror_x = BOARD_PANEL_MIRROR_X;
#if BOARD_PANEL_UC8179
  err = seeed_epaper_new_panel(SEEED_EPAPER_PANEL_UC8179, &panel_config, &g_panel);
  if (err != ESP_OK) {
    return cluster_panel("UC8179 panel init failed");
  }
  // The Seeed component configures BUSY as a floating input. The E1001 uses
  // active-low BUSY on GPIO13 with an internal pull-up (e1001.yaml). The
  // component's configure_gpio() runs in new_panel and disables the pull-up;
  // UC8179 construction does not reset, probe or wait on BUSY, so enable the
  // pull-up here before the first driver init/refresh and keep its input mode.
  esp_err_t pull_err = gpio_set_pull_mode(static_cast<gpio_num_t>(PIN_EPD_BUSY), GPIO_PULLUP_ONLY);
  if (pull_err != ESP_OK) {
    return cluster_panel("UC8179 busy pull-up config failed");
  }
  ESP_LOGI(TAG, "e-paper controller: UC8179, %dx%d gray4, buffer %u KiB in PSRAM", BOARD_WIDTH, BOARD_HEIGHT,
           static_cast<unsigned>(BOARD_FRAME_BYTES / 1024));
#else
  err = seeed_epaper_new_panel(SEEED_EPAPER_PANEL_SSD1677, &panel_config, &g_panel);
  if (err != ESP_OK) {
    return cluster_panel("e-paper panel init failed");
  }
  seeed_epaper_panel_model_t model = SEEED_EPAPER_PANEL_SSD1677;
  seeed_epaper_panel_get_model(g_panel, &model);
  ESP_LOGI(TAG, "e-paper controller: %s, %dx%d gray4, buffer %u KiB in PSRAM",
           model == SEEED_EPAPER_PANEL_SSD2677 ? "SSD2677" : "SSD1677", BOARD_WIDTH, BOARD_HEIGHT,
           static_cast<unsigned>(BOARD_FRAME_BYTES / 1024));
#endif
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
  return true;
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
