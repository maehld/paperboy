// Pin map, geometry and hardware identity of the Seeed reTerminal E1001
// (issue #759). Facts follow firmware/esphome/e1001.yaml and README.md; the
// board rail note is a behaviour reference from Tesserae's board header (no
// AGPL code is copied, see THIRD_PARTY.md).
#pragma once

// Paperboy device API hardware identifier and form factor.
#define PAPERBOY_HARDWARE "e1001"
#define PAPERBOY_KIND "e1001"

// Board feature selection for the shared firmware sources.
#define BOARD_HAS_POWER_LATCH 0
#define BOARD_HAS_BQ27220 0
#define BOARD_HAS_CHARGER_STAT 0
#define BOARD_HAS_USB_POWER 0
#define BOARD_HAS_BATTERY_ADC 1
#define BOARD_HAS_TOUCH 0
#define BOARD_HAS_LED 1
#define BOARD_HAS_EPD_EN 0
#define BOARD_PANEL_UC8179 1
#define BOARD_PANEL_MIRROR_X 0

// Panel geometry and the mounting used for the compiled screens. The E1001
// ESPHome image compiles rotation 0.
constexpr int BOARD_WIDTH = 800;
constexpr int BOARD_HEIGHT = 480;
constexpr int BOARD_GRAY_LEVELS = 4;
constexpr int BOARD_COMPILED_ROTATION = 0;
// 800 * 480 pixels at 2 bpp.
constexpr int BOARD_FRAME_BYTES = BOARD_WIDTH * BOARD_HEIGHT / 4;
constexpr int BOARD_FRAME_STRIDE = BOARD_WIDTH / 4;

// No power latch, fuel gauge or BQ25616 on the E1001; USB power is not visible
// to the ESP32, so the device reports power: "battery" (ADR 0051).
constexpr int PIN_POWER_HOLD = -1;
constexpr int PIN_POWER_LOCK = -1;
constexpr int PIN_CHARGE_ENABLE = -1;
constexpr int PIN_CHARGER_STAT = -1;
constexpr int PIN_EXTERNAL_POWER = -1;

// SHT4x room sensor on GPIO19/20 (the ESP32-S3 USB pair, so the console stays
// on UART0), address 0x44, 100 kHz. The E1001 has no other sensor-bus device.
constexpr int PIN_SENSOR_SCL = 20;
constexpr int PIN_SENSOR_SDA = 19;
constexpr int SENSOR_I2C_PORT = 0;
constexpr int SENSOR_I2C_HZ = 100000;

// The E1001 has no touch controller.
constexpr int PIN_TOUCH_SCL = -1;
constexpr int PIN_TOUCH_SDA = -1;
constexpr int TOUCH_I2C_PORT = 0;
constexpr int TOUCH_I2C_HZ = 100000;
constexpr int PIN_TOUCH_POWER = -1;
constexpr int PIN_TOUCH_INT = -1;
constexpr int PIN_TOUCH_RST = -1;

// UC8179 (GDEY075T7) e-paper panel on SPI2. The panel is write-only; GPIO8 is
// the microSD MISO line, not used by this firmware.
constexpr int PIN_EPD_CLK = 7;
constexpr int PIN_EPD_MOSI = 9;
constexpr int PIN_EPD_MISO = -1;
constexpr int PIN_EPD_CS = 10;
constexpr int PIN_EPD_DC = 11;
constexpr int PIN_EPD_RST = 12;
constexpr int PIN_EPD_BUSY = 13;
constexpr int PIN_EPD_EN = -1;
constexpr int EPD_SPI_HOST = 2;  // SPI2_HOST
constexpr int EPD_SPI_HZ = 10 * 1000 * 1000;

// No microSD handling in this firmware; do not drive its pins.
constexpr int PIN_SD_CS = -1;
constexpr int PIN_SD_EN = -1;

// Buttons from left to right: GPIO5 previous, GPIO4 next, GPIO3 green home.
// Active low with INPUT_PULLUP; EXT1 wake on GPIO3/4/5 ANY_LOW.
constexpr int PIN_BUTTON_HOME = 3;
constexpr int PIN_BUTTON_PREVIOUS = 5;
constexpr int PIN_BUTTON_NEXT = 4;

// Passive piezo buzzer on LEDC PWM; onboard green LED on GPIO6, active low.
constexpr int PIN_BUZZER = 45;
constexpr int BUZZER_FREQ_HZ = 2700;
constexpr int PIN_LED = 6;

// Battery voltage divider on ADC1 channel 0 (GPIO1), 1:2, enabled by GPIO21.
constexpr int PIN_BATTERY_ADC = 1;
constexpr int BOARD_BATTERY_ADC_CHANNEL = 0;
constexpr int PIN_BATTERY_ENABLE = 21;

// PDM microphone load-switch rail, driven low and held through deep sleep
// (behaviour reference: Tesserae E1001 board header, Seeed MicRecordToSD
// note; verify on the device).
constexpr int PIN_MIC_EN = 38;
