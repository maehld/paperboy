// HD44780 20 x 4 text display behind a PCF8574 I2C expander (default address
// 0x27, SDA GPIO21 / SCL GPIO22; the device web UI can change them in NVS).
// The expander bits are P0 RS, P1 RW, P2 EN, P3 backlight and P4..P7 D4..D7.
// The driver writes 4-bit commands and data, uploads the ADR 0155 CGRAM glyphs
// and draws rows of controller bytes.
#if defined(PAPERBOY_BOARD_ESP32_LCD2004) && PAPERBOY_BOARD_ESP32_LCD2004
#include "text_panel.h"

#include <cstring>

#include <driver/i2c_master.h>
#include <esp_log.h>
#include <esp_rom_sys.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>

#include "board.h"
#include "text_panel_settings.h"

namespace {

constexpr const char *TAG = "panel";

constexpr uint8_t PCF_RS = 0x01;
constexpr uint8_t PCF_EN = 0x04;
constexpr uint8_t PCF_BACKLIGHT = 0x08;

// DDRAM addresses of the four rows on a 20 x 4 HD44780 (the controller is
// two-line with 40-character rows).
constexpr uint8_t ROW_ADDRESS[LCD_ROWS] = {0x00, 0x40, 0x14, 0x54};

// CGRAM slots 1..5 of ADR 0155: left, right, up, down arrow and checkmark.
constexpr uint8_t GLYPHS[5][8] = {
    {0, 4, 8, 31, 8, 4, 0, 0},
    {0, 4, 2, 31, 2, 4, 0, 0},
    {4, 14, 31, 4, 4, 4, 4, 0},
    {0, 4, 4, 4, 4, 31, 14, 4},
    {0, 1, 2, 4, 20, 8, 0, 0},
};

i2c_master_bus_handle_t g_bus = nullptr;
i2c_master_dev_handle_t g_dev = nullptr;
bool g_ready = false;
bool g_backlight = true;
bool g_write_failed = false;

bool write_byte(uint8_t value) {
  if (g_dev == nullptr) {
    return false;
  }
  if (g_backlight) {
    value = static_cast<uint8_t>(value | PCF_BACKLIGHT);
  } else {
    value = static_cast<uint8_t>(value & ~PCF_BACKLIGHT);
  }
  const esp_err_t err = i2c_master_transmit(g_dev, &value, 1, 50);
  if (err != ESP_OK) {
    if (!g_write_failed) {
      ESP_LOGW(TAG, "LCD I2C write failed: %s", esp_err_to_name(err));
      g_write_failed = true;
    }
    return false;
  }
  return true;
}

void pulse(uint8_t nibble, bool rs) {
  const uint8_t base = static_cast<uint8_t>(((nibble & 0x0F) << 4) | (rs ? PCF_RS : 0));
  write_byte(static_cast<uint8_t>(base | PCF_EN));
  esp_rom_delay_us(10);
  write_byte(base);
  esp_rom_delay_us(50);
}

void send_byte(uint8_t value, bool rs) {
  pulse(static_cast<uint8_t>(value >> 4), rs);
  pulse(static_cast<uint8_t>(value & 0x0F), rs);
}

void command(uint8_t value) {
  send_byte(value, false);
  if (value == 0x01 || value == 0x02) {
    vTaskDelay(pdMS_TO_TICKS(2));
  } else {
    esp_rom_delay_us(60);
  }
}

void data(uint8_t value) { send_byte(value, true); }

bool upload_glyphs() {
  for (int i = 0; i < 5; i++) {
    command(static_cast<uint8_t>(0x40 | ((i + 1) * 8)));
    for (int row = 0; row < 8; row++) {
      data(static_cast<uint8_t>(GLYPHS[i][row] & 0x1F));
    }
  }
  return !g_write_failed;
}

}  // namespace

bool text_panel_init() {
  if (g_ready) {
    return true;
  }
  const TextPanelSettings settings = text_panel_settings_load();
  if (g_bus == nullptr) {
    i2c_master_bus_config_t bus_cfg = {};
    bus_cfg.i2c_port = static_cast<i2c_port_num_t>(LCD_I2C_PORT);
    bus_cfg.sda_io_num = static_cast<gpio_num_t>(settings.sda);
    bus_cfg.scl_io_num = static_cast<gpio_num_t>(settings.scl);
    bus_cfg.clk_source = I2C_CLK_SRC_DEFAULT;
    bus_cfg.glitch_ignore_cnt = 7;
    bus_cfg.flags.enable_internal_pullup = 1;
    const esp_err_t err = i2c_new_master_bus(&bus_cfg, &g_bus);
    if (err != ESP_OK) {
      ESP_LOGE(TAG, "LCD I2C bus init failed on SDA GPIO%u / SCL GPIO%u: %s",
               static_cast<unsigned>(settings.sda), static_cast<unsigned>(settings.scl),
               esp_err_to_name(err));
      g_bus = nullptr;
      return false;
    }
  }
  if (g_dev == nullptr) {
    i2c_device_config_t dev_cfg = {};
    dev_cfg.dev_addr_length = I2C_ADDR_BIT_LEN_7;
    dev_cfg.device_address = settings.address;
    dev_cfg.scl_speed_hz = LCD_I2C_HZ;
    const esp_err_t err = i2c_master_bus_add_device(g_bus, &dev_cfg, &g_dev);
    if (err != ESP_OK) {
      ESP_LOGE(TAG, "LCD I2C device init failed at 0x%02X: %s", settings.address,
               esp_err_to_name(err));
      g_dev = nullptr;
      return false;
    }
  }

  g_write_failed = false;
  g_backlight = true;
  // Power-on wait and the standard 4-bit reset sequence of the HD44780.
  vTaskDelay(pdMS_TO_TICKS(50));
  pulse(0x03, false);
  vTaskDelay(pdMS_TO_TICKS(5));
  pulse(0x03, false);
  vTaskDelay(pdMS_TO_TICKS(5));
  pulse(0x03, false);
  vTaskDelay(pdMS_TO_TICKS(1));
  pulse(0x02, false);
  vTaskDelay(pdMS_TO_TICKS(1));
  // 4-bit, 2 lines, 5 x 8 font; display on, cursor off; increment, no shift.
  command(0x28);
  command(0x0C);
  command(0x06);
  command(0x01);
  command(0x02);
  if (!upload_glyphs() || g_write_failed) {
    ESP_LOGW(TAG, "LCD2004 init failed; check SDA GPIO%u, SCL GPIO%u and address 0x%02X",
             static_cast<unsigned>(settings.sda), static_cast<unsigned>(settings.scl),
             settings.address);
    return false;
  }
  g_ready = true;
  ESP_LOGI(TAG, "HD44780 20x4 ready at 0x%02X (SDA GPIO%u, SCL GPIO%u)", settings.address,
           static_cast<unsigned>(settings.sda), static_cast<unsigned>(settings.scl));
  return true;
}

bool text_panel_reload() {
  if (g_dev != nullptr) {
    const esp_err_t err = i2c_master_bus_rm_device(g_dev);
    if (err != ESP_OK) {
      ESP_LOGW(TAG, "LCD I2C device remove failed: %s", esp_err_to_name(err));
    }
    g_dev = nullptr;
  }
  if (g_bus != nullptr) {
    const esp_err_t err = i2c_del_master_bus(g_bus);
    if (err != ESP_OK) {
      ESP_LOGW(TAG, "LCD I2C bus delete failed: %s", esp_err_to_name(err));
    }
    g_bus = nullptr;
  }
  g_ready = false;
  g_write_failed = false;
  return text_panel_init();
}

bool text_panel_ready() { return g_ready; }

void text_panel_draw_row(int row, const uint8_t *columns, int count) {
  if (!g_ready || columns == nullptr || row < 0 || row >= LCD_ROWS || count <= 0) {
    return;
  }
  if (count > LCD_COLUMNS) {
    count = LCD_COLUMNS;
  }
  g_write_failed = false;
  command(static_cast<uint8_t>(0x80 | ROW_ADDRESS[row]));
  for (int col = 0; col < count; col++) {
    data(columns[col]);
  }
  if (g_write_failed) {
    ESP_LOGW(TAG, "LCD2004 row %d draw failed", row);
  }
}

void text_panel_draw_rows(const uint8_t *rows, int row_count, int columns) {
  if (!g_ready || rows == nullptr || row_count <= 0 || columns <= 0) {
    return;
  }
  if (row_count > LCD_ROWS) {
    row_count = LCD_ROWS;
  }
  if (columns > LCD_COLUMNS) {
    columns = LCD_COLUMNS;
  }
  for (int row = 0; row < row_count; row++) {
    text_panel_draw_row(row, rows + static_cast<size_t>(row) * static_cast<size_t>(columns), columns);
  }
}

void text_panel_set_backlight(bool on) {
  g_backlight = on;
  if (g_dev != nullptr) {
    write_byte(0);
  }
}
#endif  // PAPERBOY_BOARD_ESP32_LCD2004
