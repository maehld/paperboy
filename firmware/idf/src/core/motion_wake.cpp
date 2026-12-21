// Motion wake setting in NVS and its one-shot suppression in RTC memory.
#include "motion_wake.h"

#include <cstring>

#include <esp_attr.h>
#include <esp_log.h>
#include <nvs.h>

namespace {

constexpr const char *TAG = "motion_wake";
constexpr const char *NVS_NAMESPACE = "paperboy";
constexpr const char *KEY_MOTION_WAKE = "motion_wake";

RTC_DATA_ATTR static uint8_t s_suppress;

}  // namespace

bool motion_wake_enabled() {
  nvs_handle_t handle;
  if (nvs_open(NVS_NAMESPACE, NVS_READONLY, &handle) != ESP_OK) {
    return false;
  }
  uint8_t value = 0;
  const bool enabled = nvs_get_u8(handle, KEY_MOTION_WAKE, &value) == ESP_OK && value != 0;
  nvs_close(handle);
  return enabled;
}

bool motion_wake_set_enabled(bool enabled) {
  nvs_handle_t handle;
  esp_err_t err = nvs_open(NVS_NAMESPACE, NVS_READWRITE, &handle);
  if (err != ESP_OK) {
    ESP_LOGW(TAG, "nvs_open failed: %s", esp_err_to_name(err));
    return false;
  }
  err = nvs_set_u8(handle, KEY_MOTION_WAKE, enabled ? 1 : 0);
  if (err == ESP_OK) {
    err = nvs_commit(handle);
  }
  nvs_close(handle);
  if (err != ESP_OK) {
    ESP_LOGW(TAG, "saving motion wake failed: %s", esp_err_to_name(err));
    return false;
  }
  return true;
}

void motion_wake_note_boot(const char *reason) {
  s_suppress = reason != nullptr && std::strcmp(reason, "motion") == 0 ? 1 : 0;
}

void motion_wake_note_input() { s_suppress = 0; }

bool motion_wake_should_arm() { return motion_wake_enabled() && s_suppress == 0; }
