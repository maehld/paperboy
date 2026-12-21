// Pin map, geometry and hardware identity of the classic ESP32 LCD2004 board:
// a 20 x 4 HD44780 text display behind a PCF8574 I2C expander on a dev board.
#pragma once

#include <cstddef>
#include <cstdint>

// Paperboy device API hardware identifier and form factor.
#define PAPERBOY_HARDWARE "lcd2004"
#define PAPERBOY_KIND "lcd2004"

// The board has no image panel. The shared core uses the text path; the image
// geometry below only satisfies the shared headers that print the dimensions.
#define BOARD_TEXT_DISPLAY 1
constexpr int BOARD_WIDTH = 20;
constexpr int BOARD_HEIGHT = 4;
constexpr int BOARD_TEXT_COLUMNS = 20;
constexpr int BOARD_TEXT_ROWS = 4;
constexpr int BOARD_GRAY_LEVELS = 1;
constexpr uint8_t BOARD_WHITE_LEVEL = 1;
constexpr int BOARD_COMPILED_ROTATION = 0;
constexpr bool BOARD_PARTIAL_SUPPORTED = false;
constexpr bool BOARD_PERSISTENT_FRAME_BUFFER = false;
constexpr int BOARD_PARTIAL_LIMIT = 0;
constexpr size_t BOARD_DOWNLOAD_BUF_SIZE = 0;

// HD44780 20 x 4 behind a PCF8574 backpack on the classic ESP32 default I2C
// pins (same as firmware/esphome/lcd2004.yaml).
constexpr int PIN_LCD_SDA = 21;
constexpr int PIN_LCD_SCL = 22;
constexpr int LCD_I2C_PORT = 0;
constexpr int LCD_I2C_HZ = 100000;
constexpr uint8_t LCD_I2C_ADDRESS = 0x27;
constexpr int LCD_COLUMNS = 20;
constexpr int LCD_ROWS = 4;
