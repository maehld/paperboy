#if defined(PAPERBOY_BOARD_STICKY) && PAPERBOY_BOARD_STICKY
#include "board.h"

#include <cstdio>
#include <cstring>

#include <driver/gpio.h>
#include <driver/ledc.h>
#include <driver/rtc_io.h>
#include <esp_adc/adc_cali.h>
#include <esp_adc/adc_cali_scheme.h>
#include <esp_adc/adc_oneshot.h>
#include <esp_log.h>
#include <esp_sleep.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>

#include "imu.h"
#include "motion_wake.h"
#include "proto.h"
#include "sleep_wake.h"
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
bool g_adc_ready = false;
adc_oneshot_unit_handle_t g_adc_unit = nullptr;
adc_cali_handle_t g_adc_cali = nullptr;
bool g_adc_cali_ok = false;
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
    } else if ((pins & button_mask) == 0 && (pins & (1ULL << PIN_IMU_INT))) {
      g_wake_reason = "motion";
      ESP_LOGI(TAG, "wake reason: motion (GPIO%d)", PIN_IMU_INT);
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
  const bool woke_from_sleep = esp_sleep_get_wakeup_cause() != ESP_SLEEP_WAKEUP_UNDEFINED;

  // Power first: preload the power latch before releasing the deep-sleep holds
  // so the board never briefly drops its own supply.
  if (woke_from_sleep) {
    gpio_set_direction(static_cast<gpio_num_t>(PIN_POWER_HOLD), GPIO_MODE_OUTPUT);
    gpio_set_level(static_cast<gpio_num_t>(PIN_POWER_HOLD), 1);
    gpio_set_direction(static_cast<gpio_num_t>(PIN_POWER_LOCK), GPIO_MODE_OUTPUT);
    gpio_set_level(static_cast<gpio_num_t>(PIN_POWER_LOCK), 1);
  }
  gpio_deep_sleep_hold_dis();

  const int held_pins[] = {
      PIN_POWER_HOLD, PIN_POWER_LOCK, PIN_CHARGE_ENABLE, PIN_EPD_EN, PIN_TOUCH_POWER, PIN_TOUCH_RST,
      PIN_BUZZER,     PIN_BUTTON_HOME, PIN_BUTTON_PREVIOUS, PIN_BUTTON_NEXT, PIN_SD_CS, PIN_SD_EN,
      PIN_MIC_EN,
  };
  for (int pin : held_pins) {
    gpio_hold_dis(static_cast<gpio_num_t>(pin));
  }

  // Power latch high, BQ25616 charge enable low (active low), panel rail on,
  // touch powered while awake.
  configure_output(PIN_POWER_HOLD, 1);
  configure_output(PIN_POWER_LOCK, 1);
  configure_output(PIN_CHARGE_ENABLE, 0);
  configure_output(PIN_EPD_EN, 1);
  configure_output(PIN_TOUCH_POWER, 1);
  configure_output(PIN_SD_CS, 1);
  configure_output(PIN_SD_EN, 0);
  configure_output(PIN_MIC_EN, 0);

  for (auto &b : g_buttons) {
    configure_input_pullup(b.gpio);
  }
  configure_input_pullup(PIN_CHARGER_STAT);
  configure_buzzer();

  decode_wake(boot_ms);

  // Let the rails and the panel supply settle (Seeed example waits 100 ms).
  vTaskDelay(pdMS_TO_TICKS(100));
}

const char *board_wake_reason() { return g_wake_reason; }

bool board_motion_wake_supported() { return true; }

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
  // The Sticky has no user LED.
}

int board_charging_state() {
  // STAT is open-drain low while charging; the pull-up yields high otherwise.
  return gpio_get_level(static_cast<gpio_num_t>(PIN_CHARGER_STAT)) == 0 ? 1 : 0;
}

bool board_usb_power() {
  if (!g_adc_ready) {
    adc_oneshot_unit_init_cfg_t unit_cfg = {};
    unit_cfg.unit_id = ADC_UNIT_1;
    if (adc_oneshot_new_unit(&unit_cfg, &g_adc_unit) == ESP_OK) {
      adc_oneshot_chan_cfg_t chan_cfg = {};
      chan_cfg.atten = ADC_ATTEN_DB_12;
      chan_cfg.bitwidth = ADC_BITWIDTH_DEFAULT;
      if (adc_oneshot_config_channel(g_adc_unit, ADC_CHANNEL_8, &chan_cfg) == ESP_OK) {
        g_adc_ready = true;
        adc_cali_curve_fitting_config_t cali_cfg = {};
        cali_cfg.unit_id = ADC_UNIT_1;
        cali_cfg.chan = ADC_CHANNEL_8;
        cali_cfg.atten = ADC_ATTEN_DB_12;
        cali_cfg.bitwidth = ADC_BITWIDTH_DEFAULT;
        if (adc_cali_create_scheme_curve_fitting(&cali_cfg, &g_adc_cali) == ESP_OK) {
          g_adc_cali_ok = true;
        }
      } else {
        ESP_LOGW(TAG, "USB power ADC channel config failed");
      }
    } else {
      ESP_LOGW(TAG, "USB power ADC init failed");
    }
  }
  if (!g_adc_ready) {
    return false;
  }
  int raw_sum = 0;
  int samples = 0;
  for (int i = 0; i < 8; i++) {
    int raw = 0;
    if (adc_oneshot_read(g_adc_unit, ADC_CHANNEL_8, &raw) == ESP_OK) {
      raw_sum += raw;
      samples++;
    }
  }
  if (samples == 0) {
    return false;
  }
  int raw = raw_sum / samples;
  int pin_mv = 0;
  if (g_adc_cali_ok) {
    if (adc_cali_raw_to_voltage(g_adc_cali, raw, &pin_mv) != ESP_OK) {
      g_adc_cali_ok = false;
    }
  }
  if (!g_adc_cali_ok) {
    // 12 dB attenuation, approximate full scale 3100 mV.
    pin_mv = raw * 3100 / 4095;
  }
  // PWR_IN_VOLT is a 5.1k/5.1k divider: battery-side voltage is twice the pin.
  const int supply_mv = pin_mv * 2;
  return supply_mv > 3000;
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

  // Clear the GT911 buffer and arm touch wake when it is enabled and INT is
  // idle high. Otherwise leave the digitiser powered down for this sleep.
  const bool touch_wake = touch_prepare_deep_sleep();

  // Arm the LSM6DS3TR-C wake-up interrupt on GPIO7 when motion wake is enabled
  // and this wake did not come from motion. Otherwise stop the IMU.
  bool motion_wake = false;
  if (motion_wake_should_arm()) {
    motion_wake = imu_prepare_wake();
  } else {
    imu_power_down();
  }

  // Hold the board power latch and charge enable through deep sleep.
  configure_output(PIN_POWER_HOLD, 1);
  configure_output(PIN_POWER_LOCK, 1);
  configure_output(PIN_CHARGE_ENABLE, 0);
  // Keep the panel rail enabled after the panel sleep command (Seeed example).
  // Touch wake keeps the digitiser rail and its reset high through deep sleep.
  configure_output(PIN_EPD_EN, 1);
  configure_output(PIN_TOUCH_POWER, touch_wake ? 1 : 0);
  configure_output(PIN_TOUCH_RST, touch_wake ? 1 : 0);
  configure_output(PIN_SD_CS, 1);
  configure_output(PIN_SD_EN, 0);
  configure_output(PIN_MIC_EN, 0);

  if (g_ledc_ready) {
    ledc_set_duty(LEDC_LOW_SPEED_MODE, LEDC_CHANNEL_0, 0);
    ledc_update_duty(LEDC_LOW_SPEED_MODE, LEDC_CHANNEL_0);
  }
  configure_output(PIN_BUZZER, 0);

  for (int pin : {PIN_POWER_HOLD, PIN_POWER_LOCK, PIN_CHARGE_ENABLE, PIN_EPD_EN, PIN_TOUCH_POWER, PIN_TOUCH_RST,
                  PIN_SD_CS, PIN_SD_EN, PIN_MIC_EN, PIN_BUZZER}) {
    gpio_hold_en(static_cast<gpio_num_t>(pin));
  }

  for (int pin : {PIN_BUTTON_HOME, PIN_BUTTON_PREVIOUS, PIN_BUTTON_NEXT}) {
    const gpio_num_t gpio = static_cast<gpio_num_t>(pin);
    configure_input_pullup(pin);
    gpio_pullup_en(gpio);
    gpio_pulldown_dis(gpio);
    gpio_hold_en(gpio);
  }

  uint64_t mask = button_mask;
  if (touch_wake) {
    rtc_gpio_init(static_cast<gpio_num_t>(PIN_TOUCH_INT));
    rtc_gpio_set_direction(static_cast<gpio_num_t>(PIN_TOUCH_INT), RTC_GPIO_MODE_INPUT_ONLY);
    rtc_gpio_pullup_en(static_cast<gpio_num_t>(PIN_TOUCH_INT));
    rtc_gpio_pulldown_dis(static_cast<gpio_num_t>(PIN_TOUCH_INT));
    mask |= 1ULL << PIN_TOUCH_INT;
  }
  if (motion_wake) {
    rtc_gpio_init(static_cast<gpio_num_t>(PIN_IMU_INT));
    rtc_gpio_set_direction(static_cast<gpio_num_t>(PIN_IMU_INT), RTC_GPIO_MODE_INPUT_ONLY);
    rtc_gpio_pullup_en(static_cast<gpio_num_t>(PIN_IMU_INT));
    rtc_gpio_pulldown_dis(static_cast<gpio_num_t>(PIN_IMU_INT));
    mask |= 1ULL << PIN_IMU_INT;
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
  ESP_LOGI(TAG, "deep sleep for %lu s (EXT1 mask 0x%llx ANY_LOW%s%s)", static_cast<unsigned long>(seconds),
           static_cast<unsigned long long>(mask), touch_wake ? " + touch GPIO21" : "",
           motion_wake ? " + motion GPIO7" : "");
  fflush(stdout);
  vTaskDelay(pdMS_TO_TICKS(50));
  esp_deep_sleep_start();
  while (true) {
    vTaskDelay(pdMS_TO_TICKS(1000));
  }
}
#endif  // PAPERBOY_BOARD_STICKY
