#include "sht4x.h"

#include <algorithm>
#include <cmath>
#include <cstddef>
#include <cstdint>

#include <esp_log.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>

namespace {

constexpr const char *TAG = "sensors";

uint8_t crc8(const uint8_t *data, size_t len) {
  uint8_t crc = 0xFF;
  for (size_t i = 0; i < len; i++) {
    crc ^= data[i];
    for (int bit = 0; bit < 8; bit++) {
      crc = (crc & 0x80) ? static_cast<uint8_t>((crc << 1) ^ 0x31) : static_cast<uint8_t>(crc << 1);
    }
  }
  return crc;
}

}  // namespace

bool sht4x_read(i2c_master_dev_handle_t dev, float &temperature_c, float &humidity_percent) {
  temperature_c = NAN;
  humidity_percent = NAN;
  if (dev == nullptr) {
    return false;
  }
  const uint8_t cmd = 0xFD;  // measure, high repeatability, heater off
  if (i2c_master_transmit(dev, &cmd, 1, 100) != ESP_OK) {
    return false;
  }
  vTaskDelay(pdMS_TO_TICKS(15));
  uint8_t raw[6] = {};
  if (i2c_master_receive(dev, raw, sizeof(raw), 100) != ESP_OK) {
    return false;
  }
  if (crc8(raw, 2) != raw[2] || crc8(raw + 3, 2) != raw[5]) {
    ESP_LOGW(TAG, "SHT4x CRC mismatch");
    return false;
  }
  const uint16_t t = (static_cast<uint16_t>(raw[0]) << 8) | raw[1];
  const uint16_t h = (static_cast<uint16_t>(raw[3]) << 8) | raw[4];
  temperature_c = -45.0f + 175.0f * static_cast<float>(t) / 65535.0f;
  humidity_percent = -6.0f + 125.0f * static_cast<float>(h) / 65535.0f;
  humidity_percent = std::max(0.0f, std::min(100.0f, humidity_percent));
  return true;
}
