// Seeed reTerminal E1003 GT911 touch. The controller shares I2C0 with the
// sensors and reports in the unmirrored 1872 x 1404 logical frame space, so no
// swap or mirror transform is applied before the shared tap/swipe engine.
#if defined(PAPERBOY_BOARD_E1003) && PAPERBOY_BOARD_E1003
#include "touch.h"

#include <cstdint>

#include <esp_log.h>

#include "board.h"
#include "gt911.h"
#include "sensors.h"
#include "touch_engine.h"

namespace {

constexpr const char *TAG = "touch";

i2c_master_bus_handle_t g_bus = nullptr;
GT911 g_gt911;
bool g_ready = false;
volatile bool g_enabled = false;

}  // namespace

void touch_init() {
  if (g_ready) {
    return;
  }
  // The GT911 shares the sensor I2C bus with the SHT4x, SY6974B and PCF8563.
  // sensors_init() runs before touch_init() and creates it.
  g_bus = sensors_i2c_bus();
  if (g_bus == nullptr) {
    ESP_LOGW(TAG, "shared touch I2C bus is not ready");
    return;
  }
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
    touch_engine_point(point.x, point.y);
    return false;
  }
  if (count == 0) {
    return touch_engine_release();
  }
  // Read error: drop the contact, as Seeed's touch task does.
  touch_engine_cancel();
  return false;
}
#endif  // PAPERBOY_BOARD_E1003
