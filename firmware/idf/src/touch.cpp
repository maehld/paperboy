#include "touch.h"

#include <algorithm>
#include <cstdint>

#include <driver/gpio.h>
#include <driver/i2c_master.h>
#include <esp_log.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>

#include "board.h"
#include "gt911.h"
#include "proto.h"
#include "sensors.h"

namespace {

constexpr const char *TAG = "touch";
constexpr int SWIPE_PX = 48;
constexpr uint32_t TAP_MAX_MS = 800;
constexpr uint32_t STALE_MS = 10000;

i2c_master_bus_handle_t g_bus = nullptr;
GT911 g_gt911;
bool g_ready = false;
volatile bool g_enabled = false;

bool g_down = false;
uint32_t g_last_ms = 0;
uint32_t g_start_ms = 0;
int g_start_x = 0;
int g_start_y = 0;
int g_page_x = 0;
int g_page_y = 0;
int g_swipe = 0;
bool g_moved = false;

#if BOARD_TOUCH_TRANSFORM
// Borrowed from Seeed's sticky_touch.cpp (MIT): scale raw touch coordinates to
// the target axis.
uint16_t scale_coordinate(uint16_t value, uint16_t source_max, uint16_t target_max) {
  const uint16_t clamped = std::min(value, source_max);
  return static_cast<uint16_t>((static_cast<uint32_t>(clamped) * target_max + source_max / 2U) / source_max);
}

// Borrowed from Seeed's sticky_touch.cpp (MIT): convert the GT911 points to
// the compiled orientation 0..799 / 0..479 (same mapping as ESPHome's
// swap_xy + mirror_x + mirror_y transform on the Sticky).
void transform_touch_coordinate(uint16_t touch_x, uint16_t touch_y, uint16_t &display_x, uint16_t &display_y) {
  const uint16_t portrait_x = scale_coordinate(touch_x, BOARD_WIDTH, BOARD_HEIGHT - 1U);
  const uint16_t mapped_y = std::min(touch_y, static_cast<uint16_t>(BOARD_HEIGHT));
  const uint16_t portrait_y = scale_coordinate(BOARD_HEIGHT - mapped_y, BOARD_HEIGHT, BOARD_WIDTH - 1U);
  const uint16_t framebuffer_x = BOARD_WIDTH - portrait_y - 1U;
  const uint16_t framebuffer_y = portrait_x;
  // The Sticky panel framebuffer is rotated by 180 degrees; expose the same
  // compiled orientation to the tap/swipe logic.
  display_x = BOARD_WIDTH - framebuffer_x - 1U;
  display_y = BOARD_HEIGHT - framebuffer_y - 1U;
}
#endif  // BOARD_TOUCH_TRANSFORM

// paperboy.h pb_touch_page: turn compiled-orientation coordinates into page
// coordinates with the server's relative rotation (ADR 0102).
void touch_page(int x, int y, int width, int height, int &page_x, int &page_y) {
  page_x = x;
  page_y = y;
  switch (pb_get_rotation()) {
    case 90:
      page_x = y;
      page_y = width - 1 - x;
      break;
    case 180:
      page_x = width - 1 - x;
      page_y = height - 1 - y;
      break;
    case 270:
      page_x = height - 1 - y;
      page_y = x;
      break;
    default:
      break;
  }
}

void contact_begin(int x, int y) {
  const uint32_t now = pb_millis();
  g_down = true;
  g_last_ms = now;
  g_start_ms = now;
  g_moved = false;
  g_swipe = 0;
  int page_x, page_y;
  touch_page(x, y, BOARD_WIDTH, BOARD_HEIGHT, page_x, page_y);
  g_start_x = page_x;
  g_start_y = page_y;
  g_page_x = page_x;
  g_page_y = page_y;
}

void contact_update(int x, int y) {
  if (!g_down) {
    return;
  }
  const uint32_t now = pb_millis();
  if (now - g_last_ms >= STALE_MS) {
    g_down = false;
    g_swipe = 0;
    g_moved = false;
    return;
  }
  g_last_ms = now;
  int page_x, page_y;
  touch_page(x, y, BOARD_WIDTH, BOARD_HEIGHT, page_x, page_y);
  g_page_x = page_x;
  g_page_y = page_y;
  const int dx = page_x - g_start_x;
  const int dy = page_y - g_start_y;
  const int adx = dx < 0 ? -dx : dx;
  const int ady = dy < 0 ? -dy : dy;
  if (adx >= SWIPE_PX && adx > ady) {
    g_moved = true;
    if (g_swipe == 0) {
      g_swipe = dx < 0 ? -1 : 1;
    }
  } else if (adx >= SWIPE_PX || ady >= SWIPE_PX) {
    g_moved = true;
  }
}

bool contact_release() {
  if (!g_down) {
    return false;
  }
  const uint32_t now = pb_millis();
  g_down = false;
  const bool expired = now - g_last_ms >= STALE_MS;
  const bool swipe = !expired && g_swipe != 0;
  const int direction = g_swipe;
  const bool tap = !expired && !swipe && !g_moved && now - g_start_ms <= TAP_MAX_MS;
  g_swipe = 0;
  g_moved = false;
  if (!swipe && !tap) {
    return false;
  }
  if (swipe) {
    const char *dir = direction < 0 ? "left" : "right";
    pb_swipe_event(dir);
    ESP_LOGI(TAG, "swipe %s", dir);
    return true;
  }
  pb_touch_event(g_page_x, g_page_y);
  ESP_LOGI(TAG, "touch x=%d y=%d (page %dx%d, rotation %d)", g_page_x, g_page_y,
           pb_get_rotation() == 90 || pb_get_rotation() == 270 ? BOARD_HEIGHT : BOARD_WIDTH,
           pb_get_rotation() == 90 || pb_get_rotation() == 270 ? BOARD_WIDTH : BOARD_HEIGHT, pb_get_rotation());
  return true;
}

void cancel_contact() {
  g_down = false;
  g_swipe = 0;
  g_moved = false;
}

}  // namespace

void touch_init() {
  if (g_ready) {
    return;
  }
#if BOARD_TOUCH_SHARED_BUS
  // E1003: the GT911 shares the sensor I2C bus with the SHT4x, SY6974B and
  // PCF8563. sensors_init() must have created it.
  g_bus = sensors_i2c_bus();
  if (g_bus == nullptr) {
    ESP_LOGW(TAG, "shared touch I2C bus is not ready");
    return;
  }
#else
  if (PIN_TOUCH_POWER >= 0) {
    gpio_config_t power = {};
    power.pin_bit_mask = 1ULL << PIN_TOUCH_POWER;
    power.mode = GPIO_MODE_OUTPUT;
    gpio_config(&power);
    gpio_set_level(static_cast<gpio_num_t>(PIN_TOUCH_POWER), 1);
    vTaskDelay(pdMS_TO_TICKS(250));
  }

  i2c_master_bus_config_t bus_cfg = {};
  bus_cfg.i2c_port = static_cast<i2c_port_num_t>(TOUCH_I2C_PORT);
  bus_cfg.sda_io_num = static_cast<gpio_num_t>(PIN_TOUCH_SDA);
  bus_cfg.scl_io_num = static_cast<gpio_num_t>(PIN_TOUCH_SCL);
  bus_cfg.clk_source = I2C_CLK_SRC_DEFAULT;
  bus_cfg.glitch_ignore_cnt = 7;
  bus_cfg.flags.enable_internal_pullup = 1;
  esp_err_t err = i2c_new_master_bus(&bus_cfg, &g_bus);
  if (err != ESP_OK) {
    ESP_LOGW(TAG, "touch I2C%d init failed: %s", TOUCH_I2C_PORT, esp_err_to_name(err));
    return;
  }
#endif
  if (!g_gt911.begin(PIN_TOUCH_INT, PIN_TOUCH_RST, BOARD_WIDTH, BOARD_HEIGHT, g_bus)) {
    ESP_LOGW(TAG, "GT911 init failed");
    g_gt911.deinit();
    return;
  }
  uint16_t sensor_w = 0, sensor_h = 0;
  g_gt911.readResolution(sensor_w, sensor_h);
  ESP_LOGI(TAG, "GT911 ready: sensor=%ux%u, address=0x%02X", sensor_w, sensor_h, g_gt911.address());
  // Publish ready only after the init I2C reads are done, so the 20 ms input
  // task cannot poll GT911 concurrently during bring-up.
  g_ready = true;
}

void touch_set_enabled(bool enabled) { g_enabled = enabled; }

bool touch_poll() {
  if (!g_ready) {
    return false;
  }
  if (!g_enabled) {
    if (g_down) {
      cancel_contact();
    }
    return false;
  }
  if (g_down && pb_millis() - g_last_ms >= STALE_MS) {
    cancel_contact();
  }
  GTPoint point = {};
  const int8_t count = g_gt911.read_points(&point, 1);
  if (count == GT911::kNoUpdate) {
    return false;
  }
  if (count > 0) {
    uint16_t display_x = 0, display_y = 0;
#if BOARD_TOUCH_TRANSFORM
    transform_touch_coordinate(point.x, point.y, display_x, display_y);
#else
    // E1003: the GT911 reports in the unmirrored logical frame space; no
    // swap or mirror is applied.
    display_x = point.x;
    display_y = point.y;
#endif
    if (!g_down) {
      contact_begin(display_x, display_y);
    } else {
      contact_update(display_x, display_y);
    }
    return false;
  }
  if (count == 0) {
    if (g_down) {
      return contact_release();
    }
    cancel_contact();
    return false;
  }
  // Read error: drop the contact, as Seeed's touch task does.
  cancel_contact();
  return false;
}
