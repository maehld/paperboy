#include "sensors.h"

#include <algorithm>
#include <cmath>
#include <cstdint>

#include <driver/gpio.h>
#include <driver/i2c_master.h>
#include <esp_adc/adc_cali.h>
#include <esp_adc/adc_cali_scheme.h>
#include <esp_adc/adc_oneshot.h>
#include <esp_log.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>

#include "board.h"
#if !PAPERBOY_BOARD_E1003
#include "bq27220.h"
#endif

namespace {

constexpr const char *TAG = "sensors";
constexpr uint8_t BQ27220_ADDR = 0x55;
constexpr uint8_t SHT4X_ADDR = 0x44;

i2c_master_bus_handle_t g_bus = nullptr;
#if !PAPERBOY_BOARD_E1003
i2c_master_dev_handle_t g_bq = nullptr;
#endif
i2c_master_dev_handle_t g_sht = nullptr;

i2c_master_dev_handle_t add_device(uint8_t address, uint32_t speed_hz) {
  i2c_device_config_t cfg = {};
  cfg.dev_addr_length = I2C_ADDR_BIT_LEN_7;
  cfg.device_address = address;
  cfg.scl_speed_hz = speed_hz;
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

#if PAPERBOY_BOARD_E1003
i2c_master_dev_handle_t g_sy6974 = nullptr;
bool g_charger_mains = false;
int g_charger_charging = -1;
bool g_charger_valid = false;
uint32_t g_charger_ms = 0;

adc_oneshot_unit_handle_t g_adc_unit = nullptr;
adc_cali_handle_t g_adc_cali = nullptr;
bool g_adc_ready = false;
bool g_adc_cali_ok = false;

// Register map checked against the SY6974B datasheet and the Zephyr/Linux
// SY6974B register descriptions. REG08: BUS_STAT bits 7:5, CHRG_STAT bits 4:3
// (0 not charging, 1 precharge, 2 fast charge, 3 termination done), PG_STAT
// bit 2. REG0A bit 7 is BUS_GD. e1003.yaml names REG0A for both; reading both
// registers keeps the cable and charge state reliable.
constexpr uint8_t SY6974_REG08 = 0x08;
constexpr uint8_t SY6974_REG0A = 0x0A;

bool read_charger_now(bool &mains, int &charging) {
  if (g_sy6974 == nullptr) {
    return false;
  }
  uint8_t reg08_cmd = SY6974_REG08;
  uint8_t reg08 = 0;
  if (i2c_master_transmit_receive(g_sy6974, &reg08_cmd, 1, &reg08, 1, 50) != ESP_OK) {
    return false;
  }
  uint8_t reg0a_cmd = SY6974_REG0A;
  uint8_t reg0a = 0;
  const bool have_reg0a =
      i2c_master_transmit_receive(g_sy6974, &reg0a_cmd, 1, &reg0a, 1, 50) == ESP_OK;
  const uint8_t vbus_stat = static_cast<uint8_t>((reg08 >> 5) & 0x07);
  const uint8_t chrg_stat = static_cast<uint8_t>((reg08 >> 3) & 0x03);
  charging = (chrg_stat == 1 || chrg_stat == 2) ? 1 : 0;
  mains = (vbus_stat != 0) || (have_reg0a && (reg0a & 0x80) != 0);
  ESP_LOGD(TAG, "SY6974B REG08=0x%02X REG0A=0x%02X (vbus=%u, chrg=%u): cable=%d charging=%d",
           reg08, have_reg0a ? reg0a : 0, vbus_stat, chrg_stat, mains ? 1 : 0, charging);
  return true;
}

void init_battery_adc() {
  adc_oneshot_unit_init_cfg_t unit_cfg = {};
  unit_cfg.unit_id = ADC_UNIT_1;
  if (adc_oneshot_new_unit(&unit_cfg, &g_adc_unit) != ESP_OK) {
    ESP_LOGW(TAG, "battery ADC unit init failed");
    return;
  }
  adc_oneshot_chan_cfg_t chan_cfg = {};
  chan_cfg.atten = ADC_ATTEN_DB_12;
  chan_cfg.bitwidth = ADC_BITWIDTH_DEFAULT;
  if (adc_oneshot_config_channel(g_adc_unit, ADC_CHANNEL_0, &chan_cfg) != ESP_OK) {
    ESP_LOGW(TAG, "battery ADC channel config failed");
    return;
  }
  g_adc_ready = true;
  adc_cali_curve_fitting_config_t cali_cfg = {};
  cali_cfg.unit_id = ADC_UNIT_1;
  cali_cfg.chan = ADC_CHANNEL_0;
  cali_cfg.atten = ADC_ATTEN_DB_12;
  cali_cfg.bitwidth = ADC_BITWIDTH_DEFAULT;
  g_adc_cali_ok = adc_cali_create_scheme_curve_fitting(&cali_cfg, &g_adc_cali) == ESP_OK;
}

bool read_battery_adc_volts(float &volts) {
  if (!g_adc_ready) {
    return false;
  }
  // Several samples per read: the ADC sits next to the panel's switching
  // supply and a single sample drifts by about 30 mV (e1003.yaml samples: 5).
  int raw_sum = 0;
  int samples = 0;
  for (int i = 0; i < 5; i++) {
    int raw = 0;
    if (adc_oneshot_read(g_adc_unit, ADC_CHANNEL_0, &raw) == ESP_OK) {
      raw_sum += raw;
      samples++;
    }
  }
  if (samples == 0) {
    return false;
  }
  const int raw = raw_sum / samples;
  int pin_mv = 0;
  if (g_adc_cali_ok) {
    if (adc_cali_raw_to_voltage(g_adc_cali, raw, &pin_mv) != ESP_OK) {
      g_adc_cali_ok = false;
    }
  }
  if (!g_adc_cali_ok) {
    pin_mv = raw * 3100 / 4095;
  }
  // The divider is 1:2 and the load switch is GPIO40.
  const int supply_mv = pin_mv * 2;
  volts = static_cast<float>(supply_mv) / 1000.0f;
  return supply_mv > 0;
}

// Seeed E10xx discharge curve used by e1003.yaml (3.27 V = 0 %, 4.15 V = 100 %).
float battery_percent_for_volts(float volts) {
  static const float curve[][2] = {
      {3.27f, 0.f},   {3.30f, 5.f},   {3.41f, 10.f}, {3.49f, 20.f},
      {3.58f, 30.f},  {3.68f, 40.f},  {3.75f, 50.f}, {3.80f, 60.f},
      {3.85f, 70.f},  {3.91f, 80.f},  {3.96f, 90.f}, {4.15f, 100.f},
  };
  const int n = static_cast<int>(sizeof(curve) / sizeof(curve[0]));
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
  return 100.0f;
}
#endif  // PAPERBOY_BOARD_E1003

}  // namespace

i2c_master_bus_handle_t sensors_i2c_bus() { return g_bus; }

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
#if PAPERBOY_BOARD_E1003
  // SHT4x shares the bus with the SY6974B, GT911 and PCF8563. The SHT4x keeps
  // its own 100 kHz device clock; the charger and touch use 400 kHz.
  g_sy6974 = add_device(CHARGER_SY6974_ADDR, SENSOR_I2C_HZ);
  g_sht = add_device(SENSOR_SHT4X_ADDR, SENSOR_SHT4X_HZ);
  init_battery_adc();
  if (g_sht != nullptr) {
    ESP_LOGI(TAG, "SHT4x on shared I2C%d (GPIO%d/%d) at 0x%02X, %d Hz", SENSOR_I2C_PORT,
             PIN_SENSOR_SDA, PIN_SENSOR_SCL, SENSOR_SHT4X_ADDR, SENSOR_SHT4X_HZ);
  }
  if (g_sy6974 != nullptr) {
    bool mains = false;
    int charging = -1;
    g_charger_ms = pb_millis();
    if (read_charger_now(mains, charging)) {
      g_charger_valid = true;
      g_charger_mains = mains;
      g_charger_charging = charging;
      ESP_LOGI(TAG, "SY6974B at 0x%02X: cable=%d charging=%d", CHARGER_SY6974_ADDR, mains ? 1 : 0,
               charging);
    } else {
      ESP_LOGW(TAG, "SY6974B at 0x%02X did not answer; power reports battery", CHARGER_SY6974_ADDR);
    }
  }
  if (i2c_master_probe(g_bus, RTC_PCF8563_ADDR, 50) == ESP_OK) {
    ESP_LOGI(TAG, "PCF8563 RTC present at 0x%02X (not used by the spike time path)",
             RTC_PCF8563_ADDR);
  } else {
    ESP_LOGW(TAG, "PCF8563 RTC at 0x%02X did not answer", RTC_PCF8563_ADDR);
  }
#else
  g_bq = add_device(BQ27220_ADDR, SENSOR_I2C_HZ);
  g_sht = add_device(SHT4X_ADDR, SENSOR_SHT4X_HZ);
  if (g_bq != nullptr) {
    bool present = bq27220_probe(g_bq);
    ESP_LOGI(TAG, "BQ27220 %s at 0x%02X", present ? "ready" : "not detected", BQ27220_ADDR);
  }
  if (g_sht != nullptr) {
    ESP_LOGI(TAG, "SHT40 on sensor bus at 0x%02X", SHT4X_ADDR);
  }
#endif
}

bool sensors_read_charger(bool &mains, int &charging) {
#if PAPERBOY_BOARD_E1003
  const uint32_t now = pb_millis();
  if (g_charger_ms != 0 && now - g_charger_ms < 500) {
    mains = g_charger_mains;
    charging = g_charger_charging;
    return g_charger_valid;
  }
  bool m = false;
  int c = -1;
  const bool ok = read_charger_now(m, c);
  g_charger_valid = ok;
  g_charger_ms = now;
  if (ok) {
    g_charger_mains = m;
    g_charger_charging = c;
  } else {
    g_charger_mains = false;
    g_charger_charging = -1;
    ESP_LOGW(TAG, "SY6974B status read failed; reporting battery");
  }
  mains = g_charger_mains;
  charging = g_charger_charging;
  return ok;
#else
  mains = board_usb_power();
  charging = board_charging_state();
  return charging >= 0;
#endif
}

PbBattery sensors_read_battery() {
  PbBattery b;
#if PAPERBOY_BOARD_E1003
  bool mains = false;
  int charging = -1;
  if (sensors_read_charger(mains, charging)) {
    b.charging = charging;
  }
  float volts = 0.0f;
  if (read_battery_adc_volts(volts)) {
    b.volts = volts;
    b.has_volts = true;
    b.percent = battery_percent_for_volts(volts);
    b.has_percent = true;
    ESP_LOGD(TAG, "battery: %.2f V, %.0f %%", static_cast<double>(b.volts),
             static_cast<double>(b.percent));
  }
#else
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
