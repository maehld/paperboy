// Seeed reTerminal E1003 sensors: SHT4x room sensor, SY6974B charger state and
// the battery ADC divider, on the shared I2C0 bus with the GT911 and PCF8563.
#if defined(PAPERBOY_BOARD_E1003) && PAPERBOY_BOARD_E1003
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

i2c_master_bus_handle_t g_bus = nullptr;
i2c_master_dev_handle_t g_sht = nullptr;
i2c_master_dev_handle_t g_sy6974 = nullptr;
// Recursive because sensors_read_battery reads the charger cache and the
// board helpers may call sensors_read_charger from the same task.
std::recursive_mutex g_sensor_mutex;

bool g_charger_valid = false;
bool g_charger_mains = false;
int g_charger_charging = -1;
uint32_t g_charger_ms = 0;

adc_oneshot_unit_handle_t g_adc_unit = nullptr;
adc_cali_handle_t g_adc_cali = nullptr;
bool g_adc_ready = false;
bool g_adc_cali_ok = false;

// SY6974B register map from the chip datasheet and the public Zephyr/Linux
// register descriptions. REG08: BUS_STAT bits 7:5, CHRG_STAT bits 4:3 (0 not
// charging, 1 precharge, 2 fast charge, 3 termination done). REG0A bit 7 is
// BUS_GD. e1003.yaml names REG0A for both; reading both keeps the cable and
// charge state reliable (confirm on hardware, see THIRD_PARTY.md).
constexpr uint8_t SY6974_REG08 = 0x08;
constexpr uint8_t SY6974_REG0A = 0x0A;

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

bool read_charger_now(bool &mains, int &charging) {
  if (g_sy6974 == nullptr) {
    return false;
  }
  uint8_t reg08_cmd = SY6974_REG08;
  uint8_t reg08 = 0;
  const bool have_reg08 =
      i2c_master_transmit_receive(g_sy6974, &reg08_cmd, 1, &reg08, 1, 50) == ESP_OK;
  uint8_t reg0a_cmd = SY6974_REG0A;
  uint8_t reg0a = 0;
  const bool have_reg0a =
      i2c_master_transmit_receive(g_sy6974, &reg0a_cmd, 1, &reg0a, 1, 50) == ESP_OK;
  if (!have_reg08 && !have_reg0a) {
    return false;
  }
  const uint8_t vbus_stat = have_reg08 ? static_cast<uint8_t>((reg08 >> 5) & 0x07) : 0;
  const uint8_t chrg_stat = have_reg08 ? static_cast<uint8_t>((reg08 >> 3) & 0x03) : 0;
  charging = have_reg08 ? ((chrg_stat == 1 || chrg_stat == 2) ? 1 : 0) : -1;
  mains = (have_reg08 && vbus_stat != 0) || (have_reg0a && (reg0a & 0x80) != 0);
  ESP_LOGD(TAG, "SY6974B REG08=0x%02X (have=%d) REG0A=0x%02X (have=%d): cable=%d charging=%d",
           reg08, have_reg08 ? 1 : 0, reg0a, have_reg0a ? 1 : 0, mains ? 1 : 0, charging);
  return true;
}

bool read_charger_cached(bool &mains, int &charging) {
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

}  // namespace

i2c_master_bus_handle_t sensors_i2c_bus() { return g_bus; }

bool sensors_read_charger(bool &mains, int &charging) {
  std::lock_guard<std::recursive_mutex> lock(g_sensor_mutex);
  return read_charger_cached(mains, charging);
}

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
    ESP_LOGI(TAG, "PCF8563 RTC present at 0x%02X (not used; the clock comes from SNTP and the sync)",
             RTC_PCF8563_ADDR);
  } else {
    ESP_LOGW(TAG, "PCF8563 RTC at 0x%02X did not answer", RTC_PCF8563_ADDR);
  }
}

PbBattery sensors_read_battery() {
  std::lock_guard<std::recursive_mutex> lock(g_sensor_mutex);
  PbBattery b;
  bool mains = false;
  int charging = -1;
  if (read_charger_cached(mains, charging)) {
    b.charging = charging;
  }
  float volts = 0.0f;
  if (read_battery_adc_volts(volts)) {
    b.volts = volts;
    b.has_volts = true;
    b.percent = battery_percent_e10xx(volts);
    b.has_percent = true;
    ESP_LOGD(TAG, "battery: %.2f V, %.0f %%", static_cast<double>(b.volts),
             static_cast<double>(b.percent));
  }
  return b;
}

bool sensors_read_sht40(float &temperature_c, float &humidity_percent) {
  std::lock_guard<std::recursive_mutex> lock(g_sensor_mutex);
  return sht4x_read(g_sht, temperature_c, humidity_percent);
}
#endif  // PAPERBOY_BOARD_E1003
