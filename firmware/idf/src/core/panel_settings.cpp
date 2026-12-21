#include "panel_settings.h"

#include <cstdint>

#include <esp_log.h>
#include <nvs.h>

namespace {

constexpr const char *TAG = "panel_settings";
constexpr const char *NVS_NAMESPACE = "paperboy";
constexpr const char *KEY_INVERT = "panel_invert";
constexpr const char *KEY_GRAY4_LUT = "panel_lut";
constexpr const char *KEY_MONO_LUT = "panel_mono_lut";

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
  uint8_t gray4_lut = 0;
  if (nvs_get_u8(handle, KEY_GRAY4_LUT, &gray4_lut) == ESP_OK &&
      gray4_lut <= static_cast<uint8_t>(PanelLutMode::Custom)) {
    settings.gray4_lut_mode = static_cast<PanelLutMode>(gray4_lut);
  }
  // An older firmware stored only panel_lut, which applied to both paths.
  // Keep it for Gray4 and leave the mono overlay on the fast custom default.
  uint8_t mono_lut = 0;
  if (nvs_get_u8(handle, KEY_MONO_LUT, &mono_lut) == ESP_OK &&
      mono_lut <= static_cast<uint8_t>(PanelLutMode::Custom)) {
    settings.mono_lut_mode = static_cast<PanelLutMode>(mono_lut);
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
    err = nvs_set_u8(handle, KEY_GRAY4_LUT, static_cast<uint8_t>(settings.gray4_lut_mode));
  }
  if (err == ESP_OK) {
    err = nvs_set_u8(handle, KEY_MONO_LUT, static_cast<uint8_t>(settings.mono_lut_mode));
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
