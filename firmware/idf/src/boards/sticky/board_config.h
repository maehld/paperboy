// Pin map, geometry and hardware identity of the Seeed reTerminal Sticky.
#pragma once

#include <cstddef>
#include <cstdint>

// Paperboy device API hardware identifier and form factor.
#define PAPERBOY_HARDWARE "sticky"
#define PAPERBOY_KIND "sticky"

// Panel geometry and the mounting used for the compiled screens.
constexpr int BOARD_WIDTH = 800;
constexpr int BOARD_HEIGHT = 480;
// Status-screen geometry and fonts use the 800 x 480 reference sizes.
constexpr int BOARD_UI_SCALE_NUM = 1;
constexpr int BOARD_UI_SCALE_DEN = 1;
constexpr int BOARD_GRAY_LEVELS = 4;
constexpr uint8_t BOARD_WHITE_LEVEL = 3;
constexpr int BOARD_COMPILED_ROTATION = 180;
// 800 * 480 pixels at 2 bpp.
constexpr int BOARD_FRAME_BYTES = BOARD_WIDTH * BOARD_HEIGHT / 4;
constexpr int BOARD_FRAME_STRIDE = BOARD_WIDTH / 4;
// 800 * 480 pixels at 1 bpp for mono partial overlay updates (1 = white).
constexpr int BOARD_MONO_BYTES = BOARD_WIDTH * BOARD_HEIGHT / 8;
constexpr int BOARD_MONO_STRIDE = BOARD_WIDTH / 8;
constexpr bool BOARD_PARTIAL_SUPPORTED = true;
constexpr bool BOARD_PERSISTENT_FRAME_BUFFER = false;
constexpr int BOARD_PARTIAL_LIMIT = 20;
// Response buffer for one QOI page, overlay or patch (ADR 0088).
constexpr size_t BOARD_DOWNLOAD_BUF_SIZE = 512 * 1024;
static_assert(BOARD_MONO_BYTES == 48000, "Sticky mono buffer must be 48000 bytes");
static_assert(BOARD_MONO_STRIDE == 100, "Sticky mono stride must be 100 bytes");

// Power and charger (same pins as firmware/esphome/sticky.yaml and Seeed's
// board/pin_config.h).
constexpr int PIN_POWER_HOLD = 45;
constexpr int PIN_POWER_LOCK = 46;
constexpr int PIN_CHARGE_ENABLE = 39;  // BQ25616 EN_BAT_CHGn, active low
constexpr int PIN_CHARGER_STAT = 40;   // BQ25616 STAT, pull-up, low = charging
constexpr int PIN_EXTERNAL_POWER = 9;  // USB 5 V divider input

// Sensor I2C bus (BQ27220, SHT40, PCF8563, LSM6DS3TR-C), 400 kHz.
constexpr int PIN_SENSOR_SCL = 0;
constexpr int PIN_SENSOR_SDA = 1;
constexpr int SENSOR_I2C_PORT = 1;
constexpr int SENSOR_I2C_HZ = 400000;

// LSM6DS3TR-C 6-axis IMU on the sensor I2C bus; INT1 is active low on GPIO7.
constexpr int PIN_IMU_INT = 7;

// GT911 touch on I2C0. The vendored Seeed GT911 component uses 100 kHz
// internally, like sticky.yaml. INT joins EXT1 when touch wake is enabled.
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
