#include "text_panel_settings.h"

#include <cstdint>

#include <esp_log.h>
#include <nvs.h>

#include "board.h"

namespace {

constexpr const char *TAG = "text_panel_settings";
constexpr const char *NVS_NAMESPACE = "paperboy";
constexpr const char *KEY_SDA = "lcd_sda";
constexpr const char *KEY_SCL = "lcd_scl";
constexpr const char *KEY_ADDRESS = "lcd_addr";

bool pin_valid(uint8_t pin) {
  // Classic ESP32 output GPIOs. Reject flash pins 6-11, UART0 1/3 and the
  // boot strapping pins 0, 2, 12 and 15; 34-39 are input only.
  if (pin > 33) {
    return false;
  }
  if (pin >= 6 && pin <= 11) {
    return false;
  }
  if (pin == 1 || pin == 3 || pin == 0 || pin == 2 || pin == 12 || pin == 15) {
    return false;
  }
  return true;
}

}  // namespace

TextPanelSettings text_panel_settings_defaults() {
  TextPanelSettings settings;
  settings.sda = static_cast<uint8_t>(PIN_LCD_SDA);
  settings.scl = static_cast<uint8_t>(PIN_LCD_SCL);
  settings.address = LCD_I2C_ADDRESS;
  return settings;
}

bool text_panel_settings_valid(const TextPanelSettings &settings) {
  return pin_valid(settings.sda) && pin_valid(settings.scl) && settings.sda != settings.scl &&
         settings.address >= 0x08 && settings.address <= 0x77;
}

TextPanelSettings text_panel_settings_load() {
  TextPanelSettings settings = text_panel_settings_defaults();
  nvs_handle_t handle;
  if (nvs_open(NVS_NAMESPACE, NVS_READONLY, &handle) != ESP_OK) {
    return settings;
  }
  uint8_t sda = 0;
  if (nvs_get_u8(handle, KEY_SDA, &sda) == ESP_OK) {
    settings.sda = sda;
  }
  uint8_t scl = 0;
  if (nvs_get_u8(handle, KEY_SCL, &scl) == ESP_OK) {
    settings.scl = scl;
  }
  uint8_t address = 0;
  if (nvs_get_u8(handle, KEY_ADDRESS, &address) == ESP_OK) {
    settings.address = address;
  }
  nvs_close(handle);
  if (!text_panel_settings_valid(settings)) {
    ESP_LOGW(TAG, "stored LCD I2C settings are invalid; using defaults");
    return text_panel_settings_defaults();
  }
  return settings;
}

bool text_panel_settings_save(const TextPanelSettings &settings) {
  if (!text_panel_settings_valid(settings)) {
    return false;
  }
  nvs_handle_t handle;
  esp_err_t err = nvs_open(NVS_NAMESPACE, NVS_READWRITE, &handle);
  if (err != ESP_OK) {
    ESP_LOGW(TAG, "nvs_open failed: %s", esp_err_to_name(err));
    return false;
  }
  err = nvs_set_u8(handle, KEY_SDA, settings.sda);
  if (err == ESP_OK) {
    err = nvs_set_u8(handle, KEY_SCL, settings.scl);
  }
  if (err == ESP_OK) {
    err = nvs_set_u8(handle, KEY_ADDRESS, settings.address);
  }
  if (err == ESP_OK) {
    err = nvs_commit(handle);
  }
  nvs_close(handle);
  if (err != ESP_OK) {
    ESP_LOGW(TAG, "saving LCD I2C settings failed: %s", esp_err_to_name(err));
    return false;
  }
  return true;
}
