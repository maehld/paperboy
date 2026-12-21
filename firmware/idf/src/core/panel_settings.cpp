#include "panel_settings.h"

#include <cstdint>

#include <esp_log.h>
#include <nvs.h>

namespace {

constexpr const char *TAG = "panel_settings";
constexpr const char *NVS_NAMESPACE = "paperboy";
constexpr const char *KEY_INVERT = "panel_invert";
constexpr const char *KEY_LUT = "panel_lut";

}  // namespace

PanelSettings panel_settings_load() {
  PanelSettings settings = panel_default_settings();
  nvs_handle_t handle;
  if (nvs_open(NVS_NAMESPACE, NVS_READONLY, &handle) != ESP_OK) {
    return settings;
  }
  uint8_t invert = 0;
  if (nvs_get_u8(handle, KEY_INVERT, &invert) == ESP_OK) {
    settings.invert_colors = invert != 0;
  }
  uint8_t lut = 0;
  if (nvs_get_u8(handle, KEY_LUT, &lut) == ESP_OK &&
      lut <= static_cast<uint8_t>(PanelLutMode::Custom)) {
    settings.lut_mode = static_cast<PanelLutMode>(lut);
  }
  nvs_close(handle);
  return settings;
}

bool panel_settings_save(const PanelSettings &settings) {
  nvs_handle_t handle;
  esp_err_t err = nvs_open(NVS_NAMESPACE, NVS_READWRITE, &handle);
  if (err != ESP_OK) {
    ESP_LOGW(TAG, "nvs_open failed: %s", esp_err_to_name(err));
    return false;
  }
  err = nvs_set_u8(handle, KEY_INVERT, settings.invert_colors ? 1 : 0);
  if (err == ESP_OK) {
    err = nvs_set_u8(handle, KEY_LUT, static_cast<uint8_t>(settings.lut_mode));
  }
  if (err == ESP_OK) {
    err = nvs_commit(handle);
  }
  nvs_close(handle);
  if (err != ESP_OK) {
    ESP_LOGW(TAG, "saving panel settings failed: %s", esp_err_to_name(err));
    return false;
  }
  return true;
}
