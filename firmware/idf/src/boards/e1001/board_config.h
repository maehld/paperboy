// Pin map, geometry and hardware identity of the Seeed reTerminal E1001.
#pragma once

#include <cstddef>
#include <cstdint>

// Paperboy device API hardware identifier and form factor.
#define PAPERBOY_HARDWARE "e1001"
#define PAPERBOY_KIND "e1001"

// Panel geometry and the mounting used for the compiled screens. The E1001
// ESPHome image compiles rotation 0 (firmware/esphome/e1001.yaml).
constexpr int BOARD_WIDTH = 800;
constexpr int BOARD_HEIGHT = 480;
// Status-screen geometry and fonts use the 800 x 480 reference sizes.
constexpr int BOARD_UI_SCALE_NUM = 1;
constexpr int BOARD_UI_SCALE_DEN = 1;
constexpr int BOARD_GRAY_LEVELS = 4;
constexpr uint8_t BOARD_WHITE_LEVEL = 3;
constexpr int BOARD_COMPILED_ROTATION = 0;
// 800 * 480 pixels at 2 bpp.
constexpr int BOARD_FRAME_BYTES = BOARD_WIDTH * BOARD_HEIGHT / 4;
constexpr int BOARD_FRAME_STRIDE = BOARD_WIDTH / 4;
// 800 * 480 pixels at 1 bpp for the full mono expose overlay (1 = white).
constexpr int BOARD_MONO_BYTES = BOARD_WIDTH * BOARD_HEIGHT / 8;
constexpr int BOARD_MONO_STRIDE = BOARD_WIDTH / 8;
// The E1001 supports partial mono overlay updates on the UC8179; grayscale
// pages remain full refresh only. A full mono refresh after 20 partials cleans
// ghosting (ADR 0239).
constexpr bool BOARD_PARTIAL_SUPPORTED = true;
constexpr bool BOARD_PERSISTENT_FRAME_BUFFER = false;
constexpr int BOARD_PARTIAL_LIMIT = 20;
// Response buffer for one QOI page, overlay or patch (ADR 0088).
constexpr size_t BOARD_DOWNLOAD_BUF_SIZE = 512 * 1024;
static_assert(BOARD_FRAME_BYTES == 96000, "E1001 gray4 buffer must be 96000 bytes");
static_assert(BOARD_MONO_BYTES == 48000, "E1001 mono buffer must be 48000 bytes");
static_assert(BOARD_MONO_STRIDE == 100, "E1001 mono stride must be 100 bytes");

// Room sensor I2C bus: SHT4x on GPIO19/20, the ESP32-S3 USB pair. The console
// and provisioning port therefore stay on UART0 (e1001.yaml).
constexpr int PIN_SENSOR_SCL = 20;
constexpr int PIN_SENSOR_SDA = 19;
constexpr int SENSOR_I2C_PORT = 0;
constexpr int SENSOR_I2C_HZ = 100000;

// UC8179 (GDEY075T7) e-paper panel on SPI2. The panel is write-only; GPIO8 is
// the microSD MISO line and is not used by this firmware.
constexpr int PIN_EPD_CLK = 7;
constexpr int PIN_EPD_MOSI = 9;
constexpr int PIN_EPD_MISO = -1;
constexpr int PIN_EPD_CS = 10;
constexpr int PIN_EPD_DC = 11;
constexpr int PIN_EPD_RST = 12;
constexpr int PIN_EPD_BUSY = 13;
constexpr int EPD_SPI_HOST = 2;  // SPI2_HOST
constexpr int EPD_SPI_HZ = 10 * 1000 * 1000;

// Buttons from left to right: GPIO5 previous, GPIO4 next, GPIO3 green home.
// Active low with INPUT_PULLUP; EXT1 wake on GPIO3/4/5 ANY_LOW.
constexpr int PIN_BUTTON_HOME = 3;
constexpr int PIN_BUTTON_PREVIOUS = 5;
constexpr int PIN_BUTTON_NEXT = 4;

// Passive piezo buzzer on LEDC PWM; onboard green LED on GPIO6, active low.
constexpr int PIN_BUZZER = 45;
constexpr int BUZZER_FREQ_HZ = 2700;
constexpr int PIN_LED = 6;

// Battery voltage divider on ADC1 channel 0 (GPIO1), 1:2, enabled by GPIO21
// high. The E1001 has no fuel gauge, charger STAT pin or USB power detect.
constexpr int PIN_BATTERY_ADC = 1;
constexpr int BOARD_BATTERY_ADC_CHANNEL = 0;
constexpr int PIN_BATTERY_ENABLE = 21;

// PDM microphone load-switch rail, parked low at boot and held in deep sleep.
// Behaviour reference: Tesserae E1001 board header and Seeed's
// MicRecordToSD note; verify on the device (THIRD_PARTY.md).
constexpr int PIN_MIC_EN = 38;
