#if defined(PAPERBOY_BOARD_STICKY) && PAPERBOY_BOARD_STICKY
#include "sensors.h"

#include <algorithm>
#include <cmath>
#include <cstdint>
#include <mutex>

#include <driver/i2c_master.h>
#include <esp_log.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>

#include "bq27220.h"
#include "board.h"
#include "imu.h"
#include "sht4x.h"

namespace {

constexpr const char *TAG = "sensors";
constexpr uint8_t BQ27220_ADDR = 0x55;
constexpr uint8_t SHT40_ADDR = 0x44;

i2c_master_bus_handle_t g_bus = nullptr;
i2c_master_dev_handle_t g_bq = nullptr;
i2c_master_dev_handle_t g_sht = nullptr;
std::mutex g_sensor_mutex;

i2c_master_dev_handle_t add_device(uint8_t address) {
  i2c_device_config_t cfg = {};
  cfg.dev_addr_length = I2C_ADDR_BIT_LEN_7;
  cfg.device_address = address;
  cfg.scl_speed_hz = SENSOR_I2C_HZ;
  i2c_master_dev_handle_t dev = nullptr;
  esp_err_t err = i2c_master_bus_add_device(g_bus, &cfg, &dev);
  if (err != ESP_OK) {
    ESP_LOGW(TAG, "add I2C device 0x%02X failed: %s", address, esp_err_to_name(err));
    return nullptr;
  }
  return dev;
}

}  // namespace

void sensors_init() {
  if (g_bus != nullptr) {
    return;
  }
  i2c_master_bus_config_t bus_cfg = {};
  bus_cfg.i2c_port = static_cast<i2c_port_num_t>(SENSOR_I2C_PORT);
  bus_cfg.sda_io_num = static_cast<gpio_num_t>(PIN_SENSOR_SDA);
  bus_cfg.scl_io_num = static_cast<gpio_num_t>(PIN_SENSOR_SCL);
  bus_cfg.clk_source = I2C_CLK_SRC_DEFAULT;
  bus_cfg.glitch_ignore_cnt = 7;
  bus_cfg.flags.enable_internal_pullup = 1;
  esp_err_t err = i2c_new_master_bus(&bus_cfg, &g_bus);
  if (err != ESP_OK) {
    ESP_LOGW(TAG, "sensor I2C bus init failed: %s", esp_err_to_name(err));
    g_bus = nullptr;
    return;
  }
  g_bq = add_device(BQ27220_ADDR);
  g_sht = add_device(SHT40_ADDR);
  if (g_bq != nullptr) {
    bool present = bq27220_probe(g_bq);
    ESP_LOGI(TAG, "BQ27220 %s at 0x%02X", present ? "ready" : "not detected", BQ27220_ADDR);
  }
  if (g_sht != nullptr) {
    ESP_LOGI(TAG, "SHT40 on sensor bus at 0x%02X", SHT40_ADDR);
  }
  imu_init(g_bus);
}

PbBattery sensors_read_battery() {
  std::lock_guard<std::mutex> lock(g_sensor_mutex);
  PbBattery b;
  b.charging = board_charging_state();
  if (g_bq == nullptr) {
    return b;
  }
  uint16_t raw = 0;
  if (bq27220_read_voltage_mv(g_bq, raw) && raw > 0) {
    b.volts = static_cast<float>(raw) / 1000.0f;
    b.has_volts = true;
  }
  if (bq27220_read_state_of_charge(g_bq, raw) && raw <= 100) {
    b.percent = static_cast<float>(raw);
    b.has_percent = true;
  }
  int16_t current = 0;
  if (bq27220_read_current_ma(g_bq, current)) {
    // Measured on the Sticky: the gauge reports current ten times too large.
    b.ma = static_cast<float>(current) / 10.0f;
    b.has_ma = true;
  }
  if (bq27220_read_remaining_capacity_mah(g_bq, raw)) {
    // Same factor as the current and as firmware/esphome/sticky.yaml.
    b.mah = static_cast<float>(raw) / 10.0f;
    b.has_mah = true;
  }
  return b;
}

i2c_master_bus_handle_t sensors_i2c_bus() { return g_bus; }

bool sensors_read_charger(bool &mains, int &charging) {
  mains = board_usb_power();
  charging = board_charging_state();
  return charging >= 0;
}

bool sensors_read_sht40(float &temperature_c, float &humidity_percent) {
  std::lock_guard<std::mutex> lock(g_sensor_mutex);
  return sht4x_read(g_sht, temperature_c, humidity_percent);
}
#endif  // PAPERBOY_BOARD_STICKY
