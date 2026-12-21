// Wake-on-touch setting in NVS and the RTC wake stub that captures a quick tap
// before the bootloader runs. Board pins select the stub's bit-bang bus.
#include "touch_wake.h"

#include <esp_attr.h>
#include <esp_log.h>
#include <esp_sleep.h>
#include <esp_rom_sys.h>
#include <nvs.h>

#include "board.h"

#if defined(PAPERBOY_BOARD_STICKY) && PAPERBOY_BOARD_STICKY
#include <soc/gpio_reg.h>
#include <soc/io_mux_reg.h>
#include <soc/soc.h>
#define PB_TOUCH_SDA_IOMUX IO_MUX_GPIO3_REG
#define PB_TOUCH_SCL_IOMUX IO_MUX_GPIO2_REG
#elif defined(PAPERBOY_BOARD_E1003) && PAPERBOY_BOARD_E1003
#include <soc/gpio_reg.h>
#include <soc/io_mux_reg.h>
#include <soc/soc.h>
#include <soc/usb_serial_jtag_reg.h>
#define PB_TOUCH_SDA_IOMUX IO_MUX_GPIO19_REG
#define PB_TOUCH_SCL_IOMUX IO_MUX_GPIO20_REG
#endif

namespace {

constexpr const char *TAG = "touch_wake";
constexpr const char *NVS_NAMESPACE = "paperboy";
constexpr const char *KEY_TOUCH_WAKE = "touch_wake";

constexpr uint32_t WAKE_ARMED_MAGIC = 0x54574131u;     // "TWA1"
constexpr uint32_t WAKE_CAPTURED_MAGIC = 0x54574331u;  // "TWC1"

struct TouchWakeCapture {
  uint32_t magic;
  uint16_t raw_x;
  uint16_t raw_y;
  uint8_t status;
  uint8_t address;
};

RTC_DATA_ATTR static TouchWakeCapture s_capture;

#if defined(PB_TOUCH_SDA_IOMUX) && defined(PB_TOUCH_SCL_IOMUX)

constexpr uint16_t GT911_STATUS_REG = 0x814e;
constexpr uint16_t GT911_POINT1_REG = 0x8150;
constexpr int I2C_HALF_US = 5;
constexpr int I2C_STRETCH_LIMIT = 100;

static inline uint32_t RTC_IRAM_ATTR pin_mux_reg(int pin) {
  return pin == PIN_TOUCH_SDA ? PB_TOUCH_SDA_IOMUX : PB_TOUCH_SCL_IOMUX;
}

static inline void RTC_IRAM_ATTR bus_release(int pin) {
  REG_WRITE(GPIO_ENABLE_W1TC_REG, 1u << pin);
}

static inline void RTC_IRAM_ATTR bus_low(int pin) {
  REG_WRITE(GPIO_OUT_W1TC_REG, 1u << pin);
  REG_WRITE(GPIO_ENABLE_W1TS_REG, 1u << pin);
}

static inline int RTC_IRAM_ATTR bus_read(int pin) {
  return (REG_READ(GPIO_IN_REG) >> pin) & 1;
}

static inline void RTC_IRAM_ATTR pin_init(int pin) {
  const uint32_t mux = pin_mux_reg(pin);
  PIN_INPUT_ENABLE(mux);
  PIN_FUNC_SELECT(mux, PIN_FUNC_GPIO);
  PIN_PULLUP_EN(mux);
  bus_release(pin);
}

static inline void RTC_IRAM_ATTR scl_high() {
  bus_release(PIN_TOUCH_SCL);
  for (int i = 0; i < I2C_STRETCH_LIMIT && bus_read(PIN_TOUCH_SCL) == 0; ++i) {
    esp_rom_delay_us(1);
  }
  esp_rom_delay_us(I2C_HALF_US);
}

static inline void RTC_IRAM_ATTR scl_low() {
  bus_low(PIN_TOUCH_SCL);
  esp_rom_delay_us(I2C_HALF_US);
}

static inline void RTC_IRAM_ATTR i2c_start() {
  bus_release(PIN_TOUCH_SDA);
  scl_high();
  bus_low(PIN_TOUCH_SDA);
  esp_rom_delay_us(I2C_HALF_US);
  scl_low();
}

static inline void RTC_IRAM_ATTR i2c_stop() {
  bus_low(PIN_TOUCH_SDA);
  scl_high();
  bus_release(PIN_TOUCH_SDA);
  esp_rom_delay_us(I2C_HALF_US);
}

static bool RTC_IRAM_ATTR i2c_write_byte(uint8_t value) {
  for (int bit = 7; bit >= 0; --bit) {
    if ((value >> bit) & 1u) {
      bus_release(PIN_TOUCH_SDA);
    } else {
      bus_low(PIN_TOUCH_SDA);
    }
    esp_rom_delay_us(I2C_HALF_US);
    scl_high();
    scl_low();
  }
  bus_release(PIN_TOUCH_SDA);
  scl_high();
  const bool ack = bus_read(PIN_TOUCH_SDA) == 0;
  scl_low();
  return ack;
}

static uint8_t RTC_IRAM_ATTR i2c_read_byte(bool ack) {
  uint8_t value = 0;
  bus_release(PIN_TOUCH_SDA);
  for (int bit = 0; bit < 8; ++bit) {
    scl_high();
    value = static_cast<uint8_t>((value << 1) | bus_read(PIN_TOUCH_SDA));
    scl_low();
  }
  if (ack) {
    bus_low(PIN_TOUCH_SDA);
  } else {
    bus_release(PIN_TOUCH_SDA);
  }
  esp_rom_delay_us(I2C_HALF_US);
  scl_high();
  scl_low();
  bus_release(PIN_TOUCH_SDA);
  return value;
}

static bool RTC_IRAM_ATTR gt911_read(uint8_t address, uint16_t reg, uint8_t *data, int len) {
  const uint8_t write_addr = static_cast<uint8_t>(address << 1);
  const uint8_t read_addr = static_cast<uint8_t>((address << 1) | 1u);
  i2c_start();
  if (!i2c_write_byte(write_addr)) {
    goto fail;
  }
  if (!i2c_write_byte(static_cast<uint8_t>(reg >> 8))) {
    goto fail;
  }
  if (!i2c_write_byte(static_cast<uint8_t>(reg & 0xffu))) {
    goto fail;
  }
  i2c_start();
  if (!i2c_write_byte(read_addr)) {
    goto fail;
  }
  for (int i = 0; i < len; ++i) {
    data[i] = i2c_read_byte(i < len - 1);
  }
  i2c_stop();
  return true;
fail:
  i2c_stop();
  return false;
}

static void RTC_IRAM_ATTR capture_touch_point() {
  if (s_capture.magic != WAKE_ARMED_MAGIC) {
    return;
  }
#if defined(PAPERBOY_BOARD_E1003) && PAPERBOY_BOARD_E1003
  CLEAR_PERI_REG_MASK(USB_SERIAL_JTAG_CONF0_REG, USB_SERIAL_JTAG_USB_PAD_ENABLE);
#endif
  pin_init(PIN_TOUCH_SCL);
  pin_init(PIN_TOUCH_SDA);
  esp_rom_delay_us(I2C_HALF_US);

  uint8_t status = 0;
  if (!gt911_read(s_capture.address, GT911_STATUS_REG, &status, 1)) {
    return;
  }
  s_capture.status = status;
  const uint8_t count = status & 0x0fu;
  if ((status & 0x80u) == 0 || count == 0 || count > 5) {
    return;
  }
  uint8_t point[4] = {};
  if (!gt911_read(s_capture.address, GT911_POINT1_REG, point, sizeof(point))) {
    return;
  }
  s_capture.raw_x = static_cast<uint16_t>(point[0] | (static_cast<uint16_t>(point[1]) << 8));
  s_capture.raw_y = static_cast<uint16_t>(point[2] | (static_cast<uint16_t>(point[3]) << 8));
  s_capture.magic = WAKE_CAPTURED_MAGIC;
}

#endif  // PB_TOUCH_SDA_IOMUX && PB_TOUCH_SCL_IOMUX

}  // namespace

bool touch_wake_enabled() {
  nvs_handle_t handle;
  if (nvs_open(NVS_NAMESPACE, NVS_READONLY, &handle) != ESP_OK) {
    return false;
  }
  uint8_t value = 0;
  const bool enabled = nvs_get_u8(handle, KEY_TOUCH_WAKE, &value) == ESP_OK && value != 0;
  nvs_close(handle);
  return enabled;
}

bool touch_wake_set_enabled(bool enabled) {
  nvs_handle_t handle;
  esp_err_t err = nvs_open(NVS_NAMESPACE, NVS_READWRITE, &handle);
  if (err != ESP_OK) {
    ESP_LOGW(TAG, "nvs_open failed: %s", esp_err_to_name(err));
    return false;
  }
  err = nvs_set_u8(handle, KEY_TOUCH_WAKE, enabled ? 1 : 0);
  if (err == ESP_OK) {
    err = nvs_commit(handle);
  }
  nvs_close(handle);
  if (err != ESP_OK) {
    ESP_LOGW(TAG, "saving touch wake failed: %s", esp_err_to_name(err));
    return false;
  }
  return true;
}

void touch_wake_arm(uint8_t address) {
  s_capture.magic = 0;
  s_capture.raw_x = 0;
  s_capture.raw_y = 0;
  s_capture.status = 0;
  s_capture.address = address;
  s_capture.magic = WAKE_ARMED_MAGIC;
}

void touch_wake_disarm() { s_capture.magic = 0; }

bool touch_wake_take_raw(uint16_t &raw_x, uint16_t &raw_y) {
  if (s_capture.magic != WAKE_CAPTURED_MAGIC) {
    if (s_capture.magic == WAKE_ARMED_MAGIC) {
      s_capture.magic = 0;
    }
    return false;
  }
  raw_x = s_capture.raw_x;
  raw_y = s_capture.raw_y;
  s_capture.magic = 0;
  return true;
}

extern "C" void RTC_IRAM_ATTR esp_wake_deep_sleep(void) {
  esp_default_wake_deep_sleep();
#if defined(PB_TOUCH_SDA_IOMUX) && defined(PB_TOUCH_SCL_IOMUX)
  capture_touch_point();
#endif
}
