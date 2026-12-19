// Pin map, geometry and hardware identity of the Seeed reTerminal E1003.
// Hardware facts follow firmware/esphome/e1003.yaml, firmware/esphome/README.md
// and docs/design/03-devices.md. Tesserae's board header was read as behaviour
// reference only; its AGPL code is not used.
#pragma once

#include <cstdint>

// Paperboy device API hardware identifier and form factor.
#define PAPERBOY_HARDWARE "e1003"
#define PAPERBOY_KIND "e1003"

// Panel geometry and the mounting used for the compiled screens.
constexpr int BOARD_WIDTH = 1872;
constexpr int BOARD_HEIGHT = 1404;
constexpr int BOARD_GRAY_LEVELS = 16;
constexpr int BOARD_COMPILED_ROTATION = 0;
// 1872 * 1404 pixels at 4 bpp (two pixels per byte).
constexpr int BOARD_FRAME_BYTES = BOARD_WIDTH * BOARD_HEIGHT / 2;  // 1,314,144
constexpr int BOARD_FRAME_STRIDE = BOARD_WIDTH / 2;              // 936 bytes/row
constexpr uint8_t BOARD_WHITE_LEVEL = 15;
constexpr size_t BOARD_DOWNLOAD_BUF_SIZE = 1024 * 1024;  // server qoiLimit 1 MiB
constexpr int BOARD_TEXT_SCALE = 4;

// Battery divider on ADC1 channel 0 (GPIO1), enable GPIO40, 1:2 divider.
constexpr int PIN_BATTERY_ADC = 1;
constexpr int PIN_BATTERY_ENABLE = 40;

// Shared I2C0 bus for SHT4x, SY6974B, PCF8563 and GT911 (GPIO19 SDA / GPIO20 SCL).
constexpr int PIN_SENSOR_SCL = 20;
constexpr int PIN_SENSOR_SDA = 19;
constexpr int SENSOR_I2C_PORT = 0;
constexpr int SENSOR_I2C_HZ = 400000;
constexpr int SENSOR_SHT4X_HZ = 100000;
constexpr uint8_t SENSOR_SHT4X_ADDR = 0x44;
constexpr uint8_t CHARGER_SY6974_ADDR = 0x6B;
constexpr uint8_t RTC_PCF8563_ADDR = 0x51;

// GT911 touch shares the sensor I2C bus; no touch power-enable pin.
// Paperboy's measured touch transform is identity (no swap/mirror).
constexpr int PIN_TOUCH_SCL = PIN_SENSOR_SCL;
constexpr int PIN_TOUCH_SDA = PIN_SENSOR_SDA;
constexpr int TOUCH_I2C_PORT = SENSOR_I2C_PORT;
constexpr int PIN_TOUCH_POWER = -1;
constexpr int PIN_TOUCH_INT = 2;
constexpr int PIN_TOUCH_RST = 48;
#define BOARD_TOUCH_SHARED_BUS 1
#define BOARD_TOUCH_TRANSFORM 0

// IT8951 e-paper controller on SPI2 (no DC pin: command/data preambles).
constexpr int PIN_EPD_CLK = 7;
constexpr int PIN_EPD_MOSI = 9;
constexpr int PIN_EPD_MISO = 8;
constexpr int PIN_EPD_CS = 10;
constexpr int PIN_EPD_RST = 12;
constexpr int PIN_EPD_BUSY = 13;  // HRDY: HIGH = ready
constexpr int PIN_EPD_EN = 11;    // panel rails / bias enable
constexpr int PIN_EPD_VCC_EN = 21;  // controller rail enable
constexpr int EPD_SPI_HOST = 2;   // SPI2_HOST
constexpr int EPD_SPI_CMD_HZ = 4 * 1000 * 1000;
constexpr int EPD_SPI_DATA_HZ = 10 * 1000 * 1000;
constexpr int EPD_VCOM_MV = 1400;
constexpr uint16_t EPD_VCOM_SELECTOR = 0x0002;
constexpr int EPD_FORCE_TEMP_C = 16;

// Buttons, active low with INPUT_PULLUP (left white previous, right white next,
// green home).
constexpr int PIN_BUTTON_HOME = 3;
constexpr int PIN_BUTTON_PREVIOUS = 5;
constexpr int PIN_BUTTON_NEXT = 4;

// Passive piezo buzzer and active-low green LED.
constexpr int PIN_BUZZER = 45;
constexpr int BUZZER_FREQ_HZ = 2700;
constexpr int PIN_LED = 16;  // active low

// Auxiliary rails shut down with deep sleep (PDM mic and microSD slot gate on
// this board; GPIO39 is the SD power gate, not GPIO16 as on the E1001).
constexpr int PIN_MIC_EN = 38;
constexpr int PIN_SD_EN = 39;
