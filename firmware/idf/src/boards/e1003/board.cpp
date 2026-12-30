// Seeed reTerminal E1003 board bring-up, buttons, buzzer, LED and deep sleep.
// Pins and power behaviour follow the hardware findings in
// docs/design/03-devices.md; Tesserae's board header notes were read as a
// behaviour reference only.
#if defined(PAPERBOY_BOARD_E1003) && PAPERBOY_BOARD_E1003
#include "board.h"

#include <cstdio>

#include <driver/gpio.h>
#include <driver/ledc.h>
#include <driver/rtc_io.h>
#include <esp_log.h>
#include <esp_sleep.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>

#include "proto.h"
#include "sleep_wake.h"
#include "sensors.h"
#include "touch.h"

namespace {

constexpr const char *TAG = "board";

struct ButtonState {
  int gpio;
  const char *role;
  bool down;
  bool queued;
  uint32_t start_ms;
};

ButtonState g_buttons[] = {
    {PIN_BUTTON_HOME, "home", false, false, 0},
    {PIN_BUTTON_PREVIOUS, "previous", false, false, 0},
    {PIN_BUTTON_NEXT, "next", false, false, 0},
};

const char *g_wake_reason = "powercycle";
bool g_ledc_ready = false;

void configure_output(int pin, int level) {
  gpio_config_t cfg = {};
  cfg.pin_bit_mask = 1ULL << pin;
  cfg.mode = GPIO_MODE_OUTPUT;
  cfg.pull_up_en = GPIO_PULLUP_DISABLE;
  cfg.pull_down_en = GPIO_PULLDOWN_DISABLE;
  cfg.intr_type = GPIO_INTR_DISABLE;
  esp_err_t err = gpio_config(&cfg);
  if (err != ESP_OK) {
    ESP_LOGW(TAG, "gpio_config output %d failed: %s", pin, esp_err_to_name(err));
  }
  gpio_set_level(static_cast<gpio_num_t>(pin), level);
}

void configure_input_pullup(int pin) {
  gpio_config_t cfg = {};
  cfg.pin_bit_mask = 1ULL << pin;
  cfg.mode = GPIO_MODE_INPUT;
  cfg.pull_up_en = GPIO_PULLUP_ENABLE;
  cfg.pull_down_en = GPIO_PULLDOWN_DISABLE;
  cfg.intr_type = GPIO_INTR_DISABLE;
  esp_err_t err = gpio_config(&cfg);
  if (err != ESP_OK) {
    ESP_LOGW(TAG, "gpio_config input %d failed: %s", pin, esp_err_to_name(err));
  }
}

void configure_buzzer() {
  ledc_timer_config_t timer = {};
  timer.speed_mode = LEDC_LOW_SPEED_MODE;
  timer.timer_num = LEDC_TIMER_0;
  timer.duty_resolution = LEDC_TIMER_10_BIT;
  timer.freq_hz = BUZZER_FREQ_HZ;
  timer.clk_cfg = LEDC_AUTO_CLK;
  if (ledc_timer_config(&timer) != ESP_OK) {
    ESP_LOGW(TAG, "buzzer timer config failed");
    return;
  }
  ledc_channel_config_t channel = {};
  channel.gpio_num = PIN_BUZZER;
  channel.speed_mode = LEDC_LOW_SPEED_MODE;
  channel.channel = LEDC_CHANNEL_0;
  channel.intr_type = LEDC_INTR_DISABLE;
  channel.timer_sel = LEDC_TIMER_0;
  channel.duty = 0;
  channel.hpoint = 0;
  if (ledc_channel_config(&channel) != ESP_OK) {
    ESP_LOGW(TAG, "buzzer channel config failed");
    return;
  }
  g_ledc_ready = true;
}

void decode_wake(uint32_t boot_ms) {
  const esp_sleep_wakeup_cause_t cause = esp_sleep_get_wakeup_cause();
  g_wake_reason = "powercycle";
  int wake_pin = 0;
  if (cause == ESP_SLEEP_WAKEUP_EXT1) {
    const uint64_t pins = esp_sleep_get_ext1_wakeup_status();
    const uint64_t button_mask =
        (1ULL << PIN_BUTTON_HOME) | (1ULL << PIN_BUTTON_PREVIOUS) | (1ULL << PIN_BUTTON_NEXT);
    if ((pins & button_mask) == 0 && (pins & (1ULL << PIN_TOUCH_INT))) {
      g_wake_reason = "touch";
      ESP_LOGI(TAG, "wake reason: touch (GPIO%d)", PIN_TOUCH_INT);
    } else {
      g_wake_reason = "button";
      const char *role = "home";
      if (pins & (1ULL << PIN_BUTTON_PREVIOUS)) {
        wake_pin = PIN_BUTTON_PREVIOUS;
        role = "previous";
      } else if (pins & (1ULL << PIN_BUTTON_NEXT)) {
        wake_pin = PIN_BUTTON_NEXT;
        role = "next";
      } else {
        wake_pin = PIN_BUTTON_HOME;
        role = "home";
      }
      for (auto &b : g_buttons) {
        if (b.gpio == wake_pin) {
          b.down = true;
          b.queued = false;
          // Start at the boot timestamp, not after the board delay, so the
          // initialisation time is not counted as part of the press.
          b.start_ms = boot_ms;
          ESP_LOGI(TAG, "wake reason: button (%s, GPIO%d)", role, wake_pin);
        }
      }
    }
  } else if (cause == ESP_SLEEP_WAKEUP_TIMER) {
    g_wake_reason = "timer";
    ESP_LOGI(TAG, "wake reason: timer");
  } else {
    ESP_LOGI(TAG, "wake reason: powercycle");
  }
}

}  // namespace

void board_init() {
  const uint32_t boot_ms = pb_millis();

  // Release the GPIO holds of the previous deep sleep (e1003.yaml on_boot),
  // including the button inputs and the I2C pads.
  gpio_deep_sleep_hold_dis();
  const int held_pins[] = {
      PIN_EPD_CS,       PIN_EPD_RST,       PIN_EPD_EN,       PIN_EPD_VCC_EN,
      PIN_LED,          PIN_MIC_EN,        PIN_SD_EN,        PIN_BATTERY_ENABLE,
      PIN_BUZZER,       PIN_TOUCH_RST,     PIN_SENSOR_SCL,   PIN_SENSOR_SDA,
      PIN_BUTTON_HOME,  PIN_BUTTON_PREVIOUS, PIN_BUTTON_NEXT,
  };
  for (int pin : held_pins) {
    gpio_hold_dis(static_cast<gpio_num_t>(pin));
  }

  // Battery divider enable on (e1003.yaml output battery_enable), rails off
  // until the panel driver brings them up, LED off (active low), buzzer idle.
  configure_output(PIN_BATTERY_ENABLE, 1);
  configure_output(PIN_EPD_CS, 0);
  configure_output(PIN_EPD_RST, 0);
  configure_output(PIN_EPD_EN, 0);
  configure_output(PIN_EPD_VCC_EN, 0);
  configure_output(PIN_MIC_EN, 0);
  configure_output(PIN_SD_EN, 0);
  configure_output(PIN_LED, 1);
  configure_buzzer();

  for (auto &b : g_buttons) {
    configure_input_pullup(b.gpio);
  }

  decode_wake(boot_ms);

  // Let the rails and the grid settle before the panel driver starts.
  vTaskDelay(pdMS_TO_TICKS(100));
}

const char *board_wake_reason() { return g_wake_reason; }

bool board_motion_wake_supported() { return false; }

bool board_poll_buttons(bool queue_events) {
  bool queued_any = false;
  const uint32_t now = pb_millis();
  for (auto &b : g_buttons) {
    const bool pressed = gpio_get_level(static_cast<gpio_num_t>(b.gpio)) == 0;
    if (!b.down && pressed) {
      b.down = true;
      b.queued = false;
      b.start_ms = now;
    }
    if (!b.down) {
      continue;
    }
    if (!pressed) {
      if (!b.queued) {
        uint32_t hold = now - b.start_ms;
        if (hold > 60000) {
          hold = 60000;
        }
        if (queue_events) {
          pb_button(b.role, hold);
          pb_time("button");
          queued_any = true;
        }
      }
      b.down = false;
      b.queued = false;
    } else if (!b.queued && now - b.start_ms >= 5000) {
      if (queue_events) {
        pb_button(b.role, 5000);
        pb_time("button");
        queued_any = true;
      }
      b.queued = true;
    }
  }
  return queued_any;
}

void board_beep() {
  if (!g_ledc_ready) {
    return;
  }
  for (int i = 0; i < 3; i++) {
    ledc_set_duty(LEDC_LOW_SPEED_MODE, LEDC_CHANNEL_0, 512);
    ledc_update_duty(LEDC_LOW_SPEED_MODE, LEDC_CHANNEL_0);
    vTaskDelay(pdMS_TO_TICKS(90));
    ledc_set_duty(LEDC_LOW_SPEED_MODE, LEDC_CHANNEL_0, 0);
    ledc_update_duty(LEDC_LOW_SPEED_MODE, LEDC_CHANNEL_0);
    if (i < 2) {
      vTaskDelay(pdMS_TO_TICKS(70));
    }
  }
}

void board_blink() {
  // Green LED on GPIO16, active low: 150 ms on / 100 ms off / 150 ms on.
  gpio_set_level(static_cast<gpio_num_t>(PIN_LED), 0);
  vTaskDelay(pdMS_TO_TICKS(150));
  gpio_set_level(static_cast<gpio_num_t>(PIN_LED), 1);
  vTaskDelay(pdMS_TO_TICKS(100));
  gpio_set_level(static_cast<gpio_num_t>(PIN_LED), 0);
  vTaskDelay(pdMS_TO_TICKS(150));
  gpio_set_level(static_cast<gpio_num_t>(PIN_LED), 1);
}

int board_charging_state() {
  bool mains = false;
  int charging = -1;
  if (!sensors_read_charger(mains, charging)) {
    return -1;
  }
  return charging;
}

bool board_usb_power() {
  bool mains = false;
  int charging = -1;
  if (!sensors_read_charger(mains, charging)) {
    return false;
  }
  return mains;
}

bool sleep_pin_high(void *ctx, uint8_t pin) {
  (void) ctx;
  return gpio_get_level(static_cast<gpio_num_t>(pin)) != 0;
}

void sleep_delay_ms(void *ctx, uint32_t ms) {
  (void) ctx;
  vTaskDelay(pdMS_TO_TICKS(ms));
}

[[noreturn]] void board_enter_deep_sleep(uint32_t seconds) {
  // Avoid sleeping with a button still held: EXT1 would wake immediately.
  // A pin that stays low after the bounded wait is left out of the mask.
  const uint8_t wake_pins[] = {PIN_BUTTON_HOME, PIN_BUTTON_PREVIOUS, PIN_BUTTON_NEXT};
  uint64_t dropped = 0;
  const uint64_t button_mask =
      pb_sleep_wait_released(wake_pins, 3, PB_SLEEP_WAKE_RELEASE_MS, sleep_pin_high, sleep_delay_ms,
                             nullptr, &dropped);
  if (dropped != 0) {
    ESP_LOGW(TAG, "button wake pin still low after %u ms; omitting mask 0x%llx",
             static_cast<unsigned>(PB_SLEEP_WAKE_RELEASE_MS), static_cast<unsigned long long>(dropped));
  }

  // Deep-sleep pin plan from e1003.yaml: cut the panel rails, touch reset, SD
  // and mic rails, battery divider and buzzer; disable the shared I2C pads.
  // Touch wake leaves TP_RST to its external pull-up and keeps the GT911
  // scanning; holding TP_RST breaks the EXT1 touch wake on this board.
  const bool touch_wake = touch_prepare_deep_sleep();
  if (g_ledc_ready) {
    ledc_set_duty(LEDC_LOW_SPEED_MODE, LEDC_CHANNEL_0, 0);
    ledc_update_duty(LEDC_LOW_SPEED_MODE, LEDC_CHANNEL_0);
  }
  configure_output(PIN_LED, 1);  // LED off, not held (e1003.yaml omits GPIO16)
  configure_output(PIN_EPD_CS, 0);
  configure_output(PIN_EPD_RST, 0);
  configure_output(PIN_EPD_EN, 0);
  configure_output(PIN_EPD_VCC_EN, 0);
  configure_output(PIN_MIC_EN, 0);
  configure_output(PIN_SD_EN, 0);
  configure_output(PIN_BATTERY_ENABLE, 0);
  configure_output(PIN_BUZZER, 0);
  if (touch_wake) {
    gpio_set_direction(static_cast<gpio_num_t>(PIN_TOUCH_RST), GPIO_MODE_INPUT);
  } else {
    configure_output(PIN_TOUCH_RST, 0);
  }

  gpio_set_direction(static_cast<gpio_num_t>(PIN_SENSOR_SCL), GPIO_MODE_DISABLE);
  gpio_set_direction(static_cast<gpio_num_t>(PIN_SENSOR_SDA), GPIO_MODE_DISABLE);

  for (int pin : {PIN_EPD_CS, PIN_EPD_RST, PIN_EPD_EN, PIN_EPD_VCC_EN, PIN_MIC_EN, PIN_SD_EN,
                  PIN_BATTERY_ENABLE, PIN_BUZZER, PIN_TOUCH_RST}) {
    if (pin == PIN_TOUCH_RST && touch_wake) {
      continue;
    }
    gpio_hold_en(static_cast<gpio_num_t>(pin));
  }

  for (int pin : {PIN_BUTTON_HOME, PIN_BUTTON_PREVIOUS, PIN_BUTTON_NEXT}) {
    const gpio_num_t gpio = static_cast<gpio_num_t>(pin);
    configure_input_pullup(pin);
    gpio_pullup_en(gpio);
    gpio_pulldown_dis(gpio);
    gpio_hold_en(gpio);
  }

  // The buttons wake the chip through EXT1, which needs the RTC peripherals
  // powered (e1003.yaml).
  esp_sleep_pd_config(ESP_PD_DOMAIN_RTC_PERIPH, ESP_PD_OPTION_ON);

  uint64_t mask = button_mask;
  if (touch_wake) {
    rtc_gpio_init(static_cast<gpio_num_t>(PIN_TOUCH_INT));
    rtc_gpio_set_direction(static_cast<gpio_num_t>(PIN_TOUCH_INT), RTC_GPIO_MODE_INPUT_ONLY);
    rtc_gpio_pullup_en(static_cast<gpio_num_t>(PIN_TOUCH_INT));
    rtc_gpio_pulldown_dis(static_cast<gpio_num_t>(PIN_TOUCH_INT));
    mask |= 1ULL << PIN_TOUCH_INT;
  }
  if (mask != 0) {
    esp_err_t err = esp_sleep_enable_ext1_wakeup(mask, ESP_EXT1_WAKEUP_ANY_LOW);
    if (err != ESP_OK) {
      ESP_LOGW(TAG, "EXT1 wake config failed: %s", esp_err_to_name(err));
    }
  }
  if (seconds > 0) {
    esp_sleep_enable_timer_wakeup(static_cast<uint64_t>(seconds) * 1000000ULL);
  }

  gpio_deep_sleep_hold_en();
  ESP_LOGI(TAG, "deep sleep for %lu s (EXT1 mask 0x%llx ANY_LOW%s)", static_cast<unsigned long>(seconds),
           static_cast<unsigned long long>(mask), touch_wake ? " + touch GPIO2" : "");
  fflush(stdout);
  vTaskDelay(pdMS_TO_TICKS(50));
  esp_deep_sleep_start();
  while (true) {
    vTaskDelay(pdMS_TO_TICKS(1000));
  }
}
#endif  // PAPERBOY_BOARD_E1003
