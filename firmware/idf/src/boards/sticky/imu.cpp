// LSM6DS3TR-C accelerometer-only wake-up interrupt for Sticky deep sleep.
#if defined(PAPERBOY_BOARD_STICKY) && PAPERBOY_BOARD_STICKY
#include "imu.h"

#include <cstdint>
#include <cstring>

#include <driver/gpio.h>
#include <driver/rtc_io.h>
#include <esp_log.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>

#include "board.h"
#include "proto.h"

namespace {

constexpr const char *TAG = "imu";
constexpr uint8_t IMU_I2C_ADDR = 0x6A;
constexpr int IMU_I2C_TIMEOUT_MS = 100;

constexpr uint8_t REG_WHO_AM_I = 0x0F;
constexpr uint8_t REG_CTRL1_XL = 0x10;
constexpr uint8_t REG_CTRL2_G = 0x11;
constexpr uint8_t REG_CTRL3_C = 0x12;
constexpr uint8_t REG_CTRL6_C = 0x15;
constexpr uint8_t REG_CTRL8_XL = 0x17;
constexpr uint8_t REG_WAKE_UP_SRC = 0x1B;
constexpr uint8_t REG_TAP_CFG = 0x58;
constexpr uint8_t REG_WAKE_UP_THS = 0x5B;
constexpr uint8_t REG_WAKE_UP_DUR = 0x5C;
constexpr uint8_t REG_MD1_CFG = 0x5E;

constexpr uint8_t WHO_AM_I_VALUE = 0x6A;
// BDU + IF_INC + H_LACTIVE: active-low interrupts, block data update, address
// auto increment.
constexpr uint8_t CTRL3_CONFIG = 0x40 | 0x04 | 0x20;
// XL_HM_MODE = 1 selects accelerometer low-power mode.
constexpr uint8_t CTRL6_XL_LOW_POWER = 0x10;
// ODR_XL = 26 Hz, FS_XL = +/-2 g; low-power because XL_HM_MODE is set.
constexpr uint8_t CTRL1_XL_26HZ_2G = 0x20;
// HP_SLOPE_XL_EN + HPCF_XL = 10: select the digital high-pass filter with a
// cutoff of ODR_XL / 9, about 2.9 Hz at 26 Hz.
constexpr uint8_t CTRL8_XL_HIGH_PASS_ODR_DIV_9 = (2 << 5) | (1 << 2);
// INTERRUPTS_ENABLE + SLOPE_FDS + LIR: enable interrupts, use the high-pass
// filter for wake-up, and latch the interrupt until WAKE_UP_SRC is read.
constexpr uint8_t TAP_CFG_WAKE_LATCHED = 0x80 | 0x10 | 0x01;
// WK_THS = 2: 1 LSB = FS_XL / 26 = 77 mg at +/-2 g, so 2 LSB = 154 mg.
// WAKE_DUR = 1: require two consecutive filtered samples above the threshold.
constexpr uint8_t WAKE_UP_THS_154MG = 0x02;
constexpr uint8_t WAKE_UP_DUR_2_SAMPLES = 1 << 5;
// Datasheet settling time at 99% for the ODR/9 high-pass filter is 15 samples,
// about 577 ms at 26 Hz. Keep a margin before routing the interrupt to INT1.
constexpr uint32_t HPF_SETTLE_MS = 700;
// INT1_WU routes the wake-up interrupt to INT1, which is wired to GPIO7.
constexpr uint8_t MD1_CFG_WAKEUP = 1 << 5;

i2c_master_dev_handle_t g_imu = nullptr;
bool g_present = false;

bool write_reg(uint8_t reg, uint8_t value) {
  if (g_imu == nullptr) {
    return false;
  }
  const uint8_t buf[2] = {reg, value};
  const esp_err_t err = i2c_master_transmit(g_imu, buf, sizeof(buf), IMU_I2C_TIMEOUT_MS);
  if (err != ESP_OK) {
    ESP_LOGW(TAG, "write register 0x%02X failed: %s", reg, esp_err_to_name(err));
    return false;
  }
  return true;
}

bool read_reg(uint8_t reg, uint8_t &value) {
  if (g_imu == nullptr) {
    return false;
  }
  const esp_err_t err = i2c_master_transmit_receive(g_imu, &reg, 1, &value, 1, IMU_I2C_TIMEOUT_MS);
  if (err != ESP_OK) {
    ESP_LOGW(TAG, "read register 0x%02X failed: %s", reg, esp_err_to_name(err));
    return false;
  }
  return true;
}

bool clear_wake_latch() {
  uint8_t source = 0;
  return read_reg(REG_WAKE_UP_SRC, source);
}

void configure_int_input() {
  rtc_gpio_deinit(static_cast<gpio_num_t>(PIN_IMU_INT));
  gpio_config_t cfg = {};
  cfg.pin_bit_mask = 1ULL << PIN_IMU_INT;
  cfg.mode = GPIO_MODE_INPUT;
  cfg.pull_up_en = GPIO_PULLUP_ENABLE;
  cfg.pull_down_en = GPIO_PULLDOWN_DISABLE;
  cfg.intr_type = GPIO_INTR_DISABLE;
  esp_err_t err = gpio_config(&cfg);
  if (err != ESP_OK) {
    ESP_LOGW(TAG, "GPIO%d input config failed: %s", PIN_IMU_INT, esp_err_to_name(err));
  }
}

}  // namespace

void imu_init(i2c_master_bus_handle_t bus) {
  if (g_imu != nullptr || bus == nullptr) {
    return;
  }
  i2c_device_config_t cfg = {};
  cfg.dev_addr_length = I2C_ADDR_BIT_LEN_7;
  cfg.device_address = IMU_I2C_ADDR;
  cfg.scl_speed_hz = SENSOR_I2C_HZ;
  esp_err_t err = i2c_master_bus_add_device(bus, &cfg, &g_imu);
  if (err != ESP_OK) {
    ESP_LOGW(TAG, "add IMU 0x%02X failed: %s", IMU_I2C_ADDR, esp_err_to_name(err));
    g_imu = nullptr;
    return;
  }
  uint8_t who = 0;
  if (!read_reg(REG_WHO_AM_I, who) || who != WHO_AM_I_VALUE) {
    ESP_LOGW(TAG, "LSM6DS3TR-C not detected at 0x%02X (WHO_AM_I 0x%02X)", IMU_I2C_ADDR, who);
    i2c_master_bus_rm_device(g_imu);
    g_imu = nullptr;
    return;
  }
  g_present = true;
  // Leave the interrupt line unrouted and idle high until wake is armed.
  imu_power_down();
  ESP_LOGI(TAG, "LSM6DS3TR-C ready at 0x%02X", IMU_I2C_ADDR);
}

bool imu_present() { return g_present; }

void imu_power_down() {
  if (!g_present) {
    return;
  }
  clear_wake_latch();
  write_reg(REG_CTRL1_XL, 0x00);
  write_reg(REG_CTRL2_G, 0x00);
  write_reg(REG_CTRL3_C, CTRL3_CONFIG);
  write_reg(REG_CTRL8_XL, 0x00);
  write_reg(REG_TAP_CFG, 0x00);
  write_reg(REG_MD1_CFG, 0x00);
  clear_wake_latch();
}

bool imu_prepare_wake() {
  if (!g_present) {
    ESP_LOGW(TAG, "motion wake unavailable: IMU not detected");
    pb_log("warn", "motion wake unavailable: IMU not detected");
    return false;
  }
  configure_int_input();
  imu_power_down();
  if (!write_reg(REG_CTRL3_C, CTRL3_CONFIG) || !write_reg(REG_CTRL6_C, CTRL6_XL_LOW_POWER) ||
      !write_reg(REG_CTRL8_XL, CTRL8_XL_HIGH_PASS_ODR_DIV_9) ||
      !write_reg(REG_TAP_CFG, TAP_CFG_WAKE_LATCHED) || !write_reg(REG_WAKE_UP_THS, WAKE_UP_THS_154MG) ||
      !write_reg(REG_WAKE_UP_DUR, WAKE_UP_DUR_2_SAMPLES) || !write_reg(REG_CTRL1_XL, CTRL1_XL_26HZ_2G)) {
    ESP_LOGW(TAG, "motion wake configuration failed");
    pb_log("warn", "motion wake configuration failed");
    imu_power_down();
    return false;
  }
  // Keep the interrupt unrouted while the high-pass filter settles and the
  // startup transient decays.
  vTaskDelay(pdMS_TO_TICKS(HPF_SETTLE_MS));
  if (!clear_wake_latch() || !write_reg(REG_MD1_CFG, MD1_CFG_WAKEUP)) {
    ESP_LOGW(TAG, "motion wake routing failed");
    pb_log("warn", "motion wake routing failed");
    imu_power_down();
    return false;
  }
  bool int_idle = false;
  int high_streak = 0;
  for (int i = 0; i < 25; ++i) {
    clear_wake_latch();
    vTaskDelay(pdMS_TO_TICKS(20));
    if (gpio_get_level(static_cast<gpio_num_t>(PIN_IMU_INT)) != 0) {
      if (++high_streak >= 3) {
        int_idle = true;
        break;
      }
    } else {
      high_streak = 0;
    }
  }
  if (!int_idle) {
    ESP_LOGW(TAG, "IMU INT still low; motion wake skipped for this sleep");
    pb_log("warn", "motion wake skipped: IMU INT still low");
    imu_power_down();
    return false;
  }
  ESP_LOGI(TAG, "motion wake armed (LSM6DS3TR-C 26 Hz low power)");
  pb_log("info", "motion wake armed");
  return true;
}
#endif  // PAPERBOY_BOARD_STICKY
