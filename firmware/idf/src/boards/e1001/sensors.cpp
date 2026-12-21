// Seeed reTerminal E1001 sensors: ADC battery voltage with Seeed's E10xx
// discharge curve and the SHT4x room sensor on GPIO19/20. No fuel gauge or
// charger state pin.
#if defined(PAPERBOY_BOARD_E1001) && PAPERBOY_BOARD_E1001
#include "sensors.h"

#include <algorithm>
#include <cmath>
#include <cstdint>
#include <mutex>

#include <driver/gpio.h>
#include <driver/i2c_master.h>
#include <esp_adc/adc_cali.h>
#include <esp_adc/adc_cali_scheme.h>
#include <esp_adc/adc_oneshot.h>
#include <esp_log.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>

#include "battery_curve.h"
#include "board.h"
#include "sht4x.h"

namespace {

constexpr const char *TAG = "sensors";
constexpr uint8_t SHT4X_ADDR = 0x44;

i2c_master_bus_handle_t g_bus = nullptr;
i2c_master_dev_handle_t g_sht = nullptr;
std::mutex g_sensor_mutex;

static_assert(PIN_BATTERY_ADC == 1 && BOARD_BATTERY_ADC_CHANNEL == 0,
              "E1001 battery divider is on GPIO1 / ADC1 channel 0");
constexpr adc_channel_t BATTERY_ADC_CHANNEL = static_cast<adc_channel_t>(BOARD_BATTERY_ADC_CHANNEL);
adc_oneshot_unit_handle_t g_bat_adc_unit = nullptr;
adc_cali_handle_t g_bat_adc_cali = nullptr;
bool g_bat_adc_ok = false;
bool g_bat_adc_cali_ok = false;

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

bool ensure_battery_adc() {
  if (g_bat_adc_ok) {
    return true;
  }
  adc_oneshot_unit_init_cfg_t unit_cfg = {};
  unit_cfg.unit_id = ADC_UNIT_1;
  if (adc_oneshot_new_unit(&unit_cfg, &g_bat_adc_unit) != ESP_OK) {
    ESP_LOGW(TAG, "battery ADC init failed");
    return false;
  }
  adc_oneshot_chan_cfg_t chan_cfg = {};
  chan_cfg.atten = ADC_ATTEN_DB_12;
  chan_cfg.bitwidth = ADC_BITWIDTH_DEFAULT;
  if (adc_oneshot_config_channel(g_bat_adc_unit, BATTERY_ADC_CHANNEL, &chan_cfg) != ESP_OK) {
    ESP_LOGW(TAG, "battery ADC channel config failed");
    return false;
  }
  adc_cali_curve_fitting_config_t cali_cfg = {};
  cali_cfg.unit_id = ADC_UNIT_1;
  cali_cfg.chan = BATTERY_ADC_CHANNEL;
  cali_cfg.atten = ADC_ATTEN_DB_12;
  cali_cfg.bitwidth = ADC_BITWIDTH_DEFAULT;
  if (adc_cali_create_scheme_curve_fitting(&cali_cfg, &g_bat_adc_cali) == ESP_OK) {
    g_bat_adc_cali_ok = true;
  }
  g_bat_adc_ok = true;
  return true;
}

float read_battery_adc_volts() {
  if (!ensure_battery_adc()) {
    return NAN;
  }
  gpio_set_level(static_cast<gpio_num_t>(PIN_BATTERY_ENABLE), 1);
  // Average eight samples: one sample carries ADC noise and Wi-Fi bursts sag
  // the cell (firmware/esphome/e1001.yaml; ADR 0170).
  float sum = 0.0f;
  int samples = 0;
  for (int i = 0; i < 8; i++) {
    if (i > 0) {
      vTaskDelay(pdMS_TO_TICKS(5));
    }
    int raw = 0;
    if (adc_oneshot_read(g_bat_adc_unit, BATTERY_ADC_CHANNEL, &raw) != ESP_OK) {
      continue;
    }
    int pin_mv = 0;
    if (g_bat_adc_cali_ok) {
      if (adc_cali_raw_to_voltage(g_bat_adc_cali, raw, &pin_mv) != ESP_OK) {
        g_bat_adc_cali_ok = false;
      }
    }
    if (!g_bat_adc_cali_ok) {
      // 12 dB attenuation, approximate full scale 3100 mV.
      pin_mv = raw * 3100 / 4095;
    }
    if (pin_mv > 0) {
      sum += static_cast<float>(pin_mv) / 1000.0f;
      samples++;
    }
  }
  if (samples == 0) {
    return NAN;
  }
  // The divider is 1:2 (multiply: 2.0 in e1001.yaml).
  return (sum / static_cast<float>(samples)) * 2.0f;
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
  g_sht = add_device(SHT4X_ADDR);
  if (g_sht != nullptr) {
    ESP_LOGI(TAG, "SHT4x on sensor bus at 0x%02X", SHT4X_ADDR);
  }
}

PbBattery sensors_read_battery() {
  std::lock_guard<std::mutex> lock(g_sensor_mutex);
  PbBattery b;
  b.charging = board_charging_state();
  const float volts = read_battery_adc_volts();
  if (std::isfinite(volts) && volts > 0.0f) {
    b.volts = volts;
    b.has_volts = true;
    b.percent = battery_percent_e10xx(volts);
    b.has_percent = true;
  }
  return b;
}

i2c_master_bus_handle_t sensors_i2c_bus() { return g_bus; }

bool sensors_read_charger(bool &mains, int &charging) {
  // The E1001 has no charger status pin or USB power detect.
  mains = false;
  charging = -1;
  return false;
}

bool sensors_read_sht40(float &temperature_c, float &humidity_percent) {
  std::lock_guard<std::mutex> lock(g_sensor_mutex);
  return sht4x_read(g_sht, temperature_c, humidity_percent);
}
#endif  // PAPERBOY_BOARD_E1001
