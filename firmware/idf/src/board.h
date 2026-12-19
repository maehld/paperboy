// Pin map, geometry and hardware identity of the Seeed reTerminal Sticky.
// Only the Sticky is in scope for this spike (issue #754).
#pragma once

#include <cstdint>

// Paperboy device API hardware identifier and form factor.
#define PAPERBOY_HARDWARE "sticky"
#define PAPERBOY_KIND "sticky"

// Panel geometry and the mounting used for the compiled screens.
constexpr int BOARD_WIDTH = 800;
constexpr int BOARD_HEIGHT = 480;
constexpr int BOARD_GRAY_LEVELS = 4;
constexpr int BOARD_COMPILED_ROTATION = 180;
// 800 * 480 pixels at 2 bpp.
constexpr int BOARD_FRAME_BYTES = BOARD_WIDTH * BOARD_HEIGHT / 4;
constexpr int BOARD_FRAME_STRIDE = BOARD_WIDTH / 4;
// 800 * 480 pixels at 1 bpp for mono partial overlay updates (1 = white).
constexpr int BOARD_MONO_BYTES = BOARD_WIDTH * BOARD_HEIGHT / 8;
constexpr int BOARD_MONO_STRIDE = BOARD_WIDTH / 8;
constexpr int BOARD_MONO_PARTIAL_LIMIT = 20;
static_assert(BOARD_MONO_BYTES == 48000, "Sticky mono buffer must be 48000 bytes");
static_assert(BOARD_MONO_STRIDE == 100, "Sticky mono stride must be 100 bytes");

// Power and charger (same pins as firmware/esphome/sticky.yaml and Seeed's
// board/pin_config.h).
constexpr int PIN_POWER_HOLD = 45;
constexpr int PIN_POWER_LOCK = 46;
constexpr int PIN_CHARGE_ENABLE = 39;  // BQ25616 EN_BAT_CHGn, active low
constexpr int PIN_CHARGER_STAT = 40;   // BQ25616 STAT, pull-up, low = charging
constexpr int PIN_EXTERNAL_POWER = 9;  // USB 5 V divider input

// Sensor I2C bus (BQ27220, SHT40, PCF8563), 400 kHz.
constexpr int PIN_SENSOR_SCL = 0;
constexpr int PIN_SENSOR_SDA = 1;
constexpr int SENSOR_I2C_PORT = 1;
constexpr int SENSOR_I2C_HZ = 400000;

// GT911 touch on I2C0. The vendored Seeed GT911 component uses 400 kHz
// internally (sticky.yaml uses 100 kHz).
constexpr int PIN_TOUCH_SCL = 2;
constexpr int PIN_TOUCH_SDA = 3;
constexpr int TOUCH_I2C_PORT = 0;
constexpr int TOUCH_I2C_HZ = 100000;
constexpr int PIN_TOUCH_POWER = 42;
constexpr int PIN_TOUCH_INT = 21;
constexpr int PIN_TOUCH_RST = 41;

// SSD1677 e-paper panel on SPI2.
constexpr int PIN_EPD_CLK = 13;
constexpr int PIN_EPD_MOSI = 14;
constexpr int PIN_EPD_MISO = 12;
constexpr int PIN_EPD_CS = 15;
constexpr int PIN_EPD_DC = 16;
constexpr int PIN_EPD_RST = 17;
constexpr int PIN_EPD_BUSY = 18;
constexpr int PIN_EPD_EN = 47;
constexpr int EPD_SPI_HOST = 2;  // SPI2_HOST
constexpr int EPD_SPI_HZ = 10 * 1000 * 1000;

// MicroSD shares SPI2; keep it deselected and powered down.
constexpr int PIN_SD_CS = 8;
constexpr int PIN_SD_EN = 10;

// Buttons, active low with INPUT_PULLUP.
constexpr int PIN_BUTTON_HOME = 4;
constexpr int PIN_BUTTON_PREVIOUS = 5;
constexpr int PIN_BUTTON_NEXT = 6;

// Passive piezo buzzer on LEDC PWM.
constexpr int PIN_BUZZER = 48;
constexpr int BUZZER_FREQ_HZ = 2700;

// Auxiliary rails shut down with deep sleep (Seeed board layout).
constexpr int PIN_MIC_EN = 38;

// Board bring-up and power.
void board_init();
const char *board_wake_reason();
int board_wake_gpio();

// Buttons: returns true when an event was queued. The wake button starts its
// hold measurement at boot; all three are polled while awake.
bool board_poll_buttons(bool queue_events);

// Buzzer (triple tone 90 ms / 70 ms at 2.7 kHz), charger STAT and USB power.
void board_beep();
int board_charging_state();
bool board_usb_power();

// Puts the panel pins and rails into the Seeed deep-sleep holds, arms EXT1
// wake on GPIO4/5/6 and the timer, and enters deep sleep (does not return).
[[noreturn]] void board_enter_deep_sleep(uint32_t seconds);
