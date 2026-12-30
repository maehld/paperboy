// Text panel I2C settings in NVS (esp32-lcd2004): SDA GPIO, SCL GPIO and the
// 7-bit PCF8574 address. Defaults come from the board config; the device web
// UI stores overrides and validates them with the same rules as the panel.
#pragma once

#include <cstdint>

struct TextPanelSettings {
  uint8_t sda;
  uint8_t scl;
  uint8_t address;
};

TextPanelSettings text_panel_settings_defaults();
// True when both pins are safe output GPIOs on the classic ESP32 and differ,
// and the address is an unreserved 7-bit I2C address.
bool text_panel_settings_valid(const TextPanelSettings &settings);
TextPanelSettings text_panel_settings_load();
bool text_panel_settings_save(const TextPanelSettings &settings);
