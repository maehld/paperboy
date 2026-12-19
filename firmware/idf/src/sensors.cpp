#include "sensors.h"

#include <algorithm>
#include <cmath>
#include <cstdint>

#include <driver/gpio.h>
#include <driver/i2c_master.h>
#include <esp_log.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>

#include "board.h"
#if BOARD_HAS_BQ27220
#include "bq27220.h"
#endif
#if BOARD_HAS_BATTERY_ADC
#include <esp_adc/adc_cali.h>
#include <esp_adc/adc_cali_scheme.h>
#include <esp_adc/adc_oneshot.h>
#endif

namespace {

constexpr const char *TAG = "sensors";
#if BOARD_HAS_BQ27220
constexpr uint8_t BQ27220_ADDR = 0x55;
#endif
constexpr uint8_t SHT40_ADDR = 0x44;

i2c_master_bus_handle_t g_bus = nullptr;
#if BOARD_HAS_BQ27220
i2c_master_dev_handle_t g_bq = nullptr;
#endif
i2c_master_dev_handle_t g_sht = nullptr;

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

#if BOARD_HAS_BATTERY_ADC
static_assert(PIN_BATTERY_ADC == 1 && BOARD_BATTERY_ADC_CHANNEL == 0,
              "E1001 battery divider is on GPIO1 / ADC1 channel 0");
constexpr adc_channel_t BATTERY_ADC_CHANNEL =
    static_cast<adc_channel_t>(BOARD_BATTERY_ADC_CHANNEL);
adc_oneshot_unit_handle_t g_bat_adc_unit = nullptr;
adc_cali_handle_t g_bat_adc_cali = nullptr;
bool g_bat_adc_ok = false;
bool g_bat_adc_cali_ok = false;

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
  // GPIO1 -> ADC1 channel 0 on the ESP32-S3 (checked by the static_assert
  // above; the GPIO pin and channel live in board_e1001.h).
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

float battery_percent_from_volts(float volts) {
  // Seeed's E10xx single-cell LiPo curve (firmware/esphome/e1001.yaml),
  // linearly interpolated and clamped to 0..100.
  static const float curve[][2] = {
      {3.27f, 0.f},   {3.30f, 5.f},   {3.41f, 10.f}, {3.49f, 20.f},
      {3.58f, 30.f},  {3.68f, 40.f},  {3.75f, 50.f}, {3.80f, 60.f},
      {3.85f, 70.f},  {3.91f, 80.f},  {3.96f, 90.f}, {4.15f, 100.f},
  };
  const int n = sizeof(curve) / sizeof(curve[0]);
  if (volts >= curve[n - 1][0]) {
    return curve[n - 1][1];
  }
  if (volts <= curve[0][0]) {
    return curve[0][1];
  }
  for (int i = 1; i < n; i++) {
    if (volts <= curve[i][0]) {
      const float v0 = curve[i - 1][0];
      const float p0 = curve[i - 1][1];
      return p0 + (curve[i][1] - p0) * (volts - v0) / (curve[i][0] - v0);
    }
  }
  return curve[n - 1][1];
}

float read_battery_adc_volts() {
  if (!ensure_battery_adc()) {
    return NAN;
  }
  if (PIN_BATTERY_ENABLE >= 0) {
    gpio_set_level(static_cast<gpio_num_t>(PIN_BATTERY_ENABLE), 1);
  }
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
#endif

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
#if BOARD_HAS_BQ27220
  g_bq = add_device(BQ27220_ADDR);
  if (g_bq != nullptr) {
    bool present = bq27220_probe(g_bq);
    ESP_LOGI(TAG, "BQ27220 %s at 0x%02X", present ? "ready" : "not detected", BQ27220_ADDR);
  }
#endif
  g_sht = add_device(SHT40_ADDR);
  if (g_sht != nullptr) {
    ESP_LOGI(TAG, "SHT40 on sensor bus at 0x%02X", SHT40_ADDR);
  }
}

PbBattery sensors_read_battery() {
  PbBattery b;
  b.charging = board_charging_state();
#if BOARD_HAS_BQ27220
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
#elif BOARD_HAS_BATTERY_ADC
  const float volts = read_battery_adc_volts();
  if (std::isfinite(volts) && volts > 0.0f) {
    b.volts = volts;
    b.has_volts = true;
    b.percent = battery_percent_from_volts(volts);
    b.has_percent = true;
  }
#endif
  return b;
}

bool sensors_read_sht40(float &temperature_c, float &humidity_percent) {
  temperature_c = NAN;
  humidity_percent = NAN;
  if (g_sht == nullptr) {
    return false;
  }
  const uint8_t cmd = 0xFD;  // measure, high repeatability, heater off
  if (i2c_master_transmit(g_sht, &cmd, 1, 100) != ESP_OK) {
    return false;
  }
  vTaskDelay(pdMS_TO_TICKS(15));
  uint8_t raw[6] = {};
  if (i2c_master_receive(g_sht, raw, sizeof(raw), 100) != ESP_OK) {
    return false;
  }
  if (crc8(raw, 2) != raw[2] || crc8(raw + 3, 2) != raw[5]) {
    ESP_LOGW(TAG, "SHT40 CRC mismatch");
    return false;
  }
  const uint16_t t = (static_cast<uint16_t>(raw[0]) << 8) | raw[1];
  const uint16_t h = (static_cast<uint16_t>(raw[3]) << 8) | raw[4];
  temperature_c = -45.0f + 175.0f * static_cast<float>(t) / 65535.0f;
  humidity_percent = -6.0f + 125.0f * static_cast<float>(h) / 65535.0f;
  humidity_percent = std::max(0.0f, std::min(100.0f, humidity_percent));
  return true;
}
