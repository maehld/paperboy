// Classic ESP32 LCD2004 board backend: mains powered, no buttons, no deep
// sleep, no buzzer, no battery and no sensors. The backlight blinks for alerts.
#if defined(PAPERBOY_BOARD_ESP32_LCD2004) && PAPERBOY_BOARD_ESP32_LCD2004
#include "board.h"

#include <esp_log.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>

#include "text_panel.h"

namespace {

constexpr const char *TAG = "board";

const char *g_wake_reason = "powercycle";

}  // namespace

void board_init() {
  g_wake_reason = "powercycle";
}

const char *board_wake_reason() { return g_wake_reason; }

bool board_motion_wake_supported() { return false; }

bool board_poll_buttons(bool queue_events) {
  (void) queue_events;
  return false;
}

void board_beep() {
  // The LCD2004 has no buzzer.
}

void board_blink() {
  // Flash the backlight like firmware/esphome/lcd2004.yaml.
  text_panel_set_backlight(false);
  vTaskDelay(pdMS_TO_TICKS(200));
  text_panel_set_backlight(true);
  vTaskDelay(pdMS_TO_TICKS(150));
  text_panel_set_backlight(false);
  vTaskDelay(pdMS_TO_TICKS(200));
  text_panel_set_backlight(true);
}

int board_charging_state() {
  // Mains powered and no charger state pin.
  return -1;
}

bool board_usb_power() {
  // Text displays run on mains power (ADR 0044, 0051).
  return true;
}

[[noreturn]] void board_enter_deep_sleep(uint32_t seconds) {
  // The LCD2004 never sleeps; the text cycle stays awake and polls. Keep the
  // display alive if a shared path ever calls this by mistake.
  (void) seconds;
  ESP_LOGE(TAG, "LCD2004 has no deep sleep");
  for (;;) {
    vTaskDelay(pdMS_TO_TICKS(1000));
  }
}
#endif  // PAPERBOY_BOARD_ESP32_LCD2004
