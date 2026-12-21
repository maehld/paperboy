// Seeed reTerminal Sticky GT911 touch on I2C0 with the measured Sticky
// coordinate transform and the shared tap/swipe engine.
#if defined(PAPERBOY_BOARD_STICKY) && PAPERBOY_BOARD_STICKY
#include "touch.h"

#include <algorithm>
#include <cstdint>
#include <cstring>
#include <mutex>

#include <driver/gpio.h>
#include <driver/i2c_master.h>
#include <driver/rtc_io.h>
#include <esp_log.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>

#include "board.h"
#include "gt911.h"
#include "proto.h"
#include "touch_engine.h"
#include "touch_wake.h"

namespace {

constexpr const char *TAG = "touch";
constexpr uint32_t WAKE_LIVE_WINDOW_MS = 120;

i2c_master_bus_handle_t g_bus = nullptr;
GT911 g_gt911;
bool g_ready = false;
volatile bool g_enabled = false;
std::mutex g_touch_mutex;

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

uint16_t map_coordinate(uint16_t value, uint16_t source_max, uint16_t target_max) {
  if (source_max == 0) {
    return 0;
  }
  const uint32_t mapped = (static_cast<uint32_t>(value) * target_max) / source_max;
  return static_cast<uint16_t>(mapped > 0xFFFFU ? 0xFFFFU : mapped);
}

void feed_mapped_point(uint16_t touch_x, uint16_t touch_y) {
  uint16_t display_x = 0;
  uint16_t display_y = 0;
  transform_touch_coordinate(touch_x, touch_y, display_x, display_y);
  touch_engine_point(display_x, display_y);
}

void configure_int_input() {
  gpio_config_t cfg = {};
  cfg.pin_bit_mask = 1ULL << PIN_TOUCH_INT;
  cfg.mode = GPIO_MODE_INPUT;
  cfg.pull_up_en = GPIO_PULLUP_ENABLE;
  cfg.pull_down_en = GPIO_PULLDOWN_DISABLE;
  cfg.intr_type = GPIO_INTR_DISABLE;
  if (gpio_config(&cfg) != ESP_OK) {
    ESP_LOGW(TAG, "touch INT pin config failed");
  }
}

void replay_wake_capture(uint16_t raw_x, uint16_t raw_y, uint16_t sensor_w, uint16_t sensor_h) {
  // A finger still on the glass after the reset reports live points; use them
  // instead of synthesising a second event from the stub capture.
  const uint32_t start = pb_millis();
  GTPoint point = {};
  while (pb_millis() - start < WAKE_LIVE_WINDOW_MS) {
    const int8_t count = g_gt911.read_points(&point, 1);
    if (count > 0) {
      feed_mapped_point(point.x, point.y);
      ESP_LOGI(TAG, "touch wake live point x=%u y=%u", point.x, point.y);
      return;
    }
    vTaskDelay(pdMS_TO_TICKS(5));
  }
  const uint16_t touch_x = map_coordinate(raw_x, sensor_w, BOARD_WIDTH);
  const uint16_t touch_y = map_coordinate(raw_y, sensor_h, BOARD_HEIGHT);
  uint16_t display_x = 0;
  uint16_t display_y = 0;
  transform_touch_coordinate(touch_x, touch_y, display_x, display_y);
  touch_engine_point(display_x, display_y);
  const uint32_t raw_x32 = raw_x;
  const uint32_t raw_y32 = raw_y;
  (void)touch_engine_release();
  ESP_LOGI(TAG, "touch wake recovered from RTC capture raw=(%lu,%lu) display=(%u,%u)",
           static_cast<unsigned long>(raw_x32), static_cast<unsigned long>(raw_y32), display_x, display_y);
}

}  // namespace

bool touch_supported() { return true; }

void touch_init() {
  if (g_ready) {
    return;
  }
  gpio_hold_dis(static_cast<gpio_num_t>(PIN_TOUCH_INT));
  rtc_gpio_deinit(static_cast<gpio_num_t>(PIN_TOUCH_INT));
  gpio_config_t power = {};
  power.pin_bit_mask = 1ULL << PIN_TOUCH_POWER;
  power.mode = GPIO_MODE_OUTPUT;
  gpio_config(&power);
  gpio_set_level(static_cast<gpio_num_t>(PIN_TOUCH_POWER), 1);
  vTaskDelay(pdMS_TO_TICKS(250));

  i2c_master_bus_config_t bus_cfg = {};
  bus_cfg.i2c_port = static_cast<i2c_port_num_t>(TOUCH_I2C_PORT);
  bus_cfg.sda_io_num = static_cast<gpio_num_t>(PIN_TOUCH_SDA);
  bus_cfg.scl_io_num = static_cast<gpio_num_t>(PIN_TOUCH_SCL);
  bus_cfg.clk_source = I2C_CLK_SRC_DEFAULT;
  bus_cfg.glitch_ignore_cnt = 7;
  bus_cfg.flags.enable_internal_pullup = 1;
  esp_err_t err = i2c_new_master_bus(&bus_cfg, &g_bus);
  if (err != ESP_OK) {
    ESP_LOGW(TAG, "touch I2C0 init failed: %s", esp_err_to_name(err));
    return;
  }
  if (!g_gt911.begin(PIN_TOUCH_INT, PIN_TOUCH_RST, BOARD_WIDTH, BOARD_HEIGHT, g_bus)) {
    ESP_LOGW(TAG, "GT911 init failed");
    g_gt911.deinit();
    return;
  }
  configure_int_input();
  uint16_t sensor_w = 0, sensor_h = 0;
  g_gt911.readResolution(sensor_w, sensor_h);
  ESP_LOGI(TAG, "GT911 ready: sensor=%ux%u, address=0x%02X", sensor_w, sensor_h, g_gt911.address());
  uint16_t raw_x = 0;
  uint16_t raw_y = 0;
  const bool captured = touch_wake_take_raw(raw_x, raw_y);
  if (captured && std::strcmp(board_wake_reason(), "touch") == 0) {
    replay_wake_capture(raw_x, raw_y, sensor_w, sensor_h);
  } else if (captured) {
    ESP_LOGI(TAG, "discarding touch capture for wake reason %s", board_wake_reason());
  }
  g_ready = true;
}

void touch_set_enabled(bool enabled) { g_enabled = enabled; }

bool touch_poll() {
  if (!g_ready) {
    return false;
  }
  std::lock_guard<std::mutex> lock(g_touch_mutex);
  if (!g_enabled) {
    touch_engine_cancel();
    return false;
  }
  touch_engine_tick();
  GTPoint point = {};
  const int8_t count = g_gt911.read_points(&point, 1);
  if (count == GT911::kNoUpdate) {
    return false;
  }
  if (count > 0) {
    feed_mapped_point(point.x, point.y);
    return false;
  }
  if (count == 0) {
    return touch_engine_release();
  }
  // Read error: drop the contact, as Seeed's touch task does.
  touch_engine_cancel();
  return false;
}

bool touch_prepare_deep_sleep() {
  touch_wake_disarm();
  std::lock_guard<std::mutex> lock(g_touch_mutex);
  if (!touch_wake_enabled() || !g_ready) {
    return false;
  }
  bool int_idle = false;
  for (int i = 0; i < 10; ++i) {
    g_gt911.clearStatus();
    vTaskDelay(pdMS_TO_TICKS(10));
    if (gpio_get_level(static_cast<gpio_num_t>(PIN_TOUCH_INT)) != 0) {
      int_idle = true;
      break;
    }
  }
  if (!int_idle) {
    ESP_LOGW(TAG, "touch INT still low; touch wake skipped for this sleep");
    return false;
  }
  touch_wake_arm(g_gt911.address());
  ESP_LOGI(TAG, "touch wake armed (GT911 0x%02X)", g_gt911.address());
  return true;
}
#endif  // PAPERBOY_BOARD_STICKY
