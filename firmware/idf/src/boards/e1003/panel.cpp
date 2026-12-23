// Seeed reTerminal E1003 panel backend: IT8951 16-level grayscale controller
// over SPI at 1872x1404, 4 bpp packed (two pixels per byte).
//
// The IT8951 command/register protocol, 16-bit SPI preamble framing, pin and
// reset/power sequence shape are adapted from bitbank2/FastEPD (Apache-2.0,
// commit 4eb83bb90c9a8a04c6fd2b73f64cfe76aba1547f); see THIRD_PARTY.md.
// E1003 hardware values - VCOM 1400 mV selector 0x0002, forced 16 C, mirror-X
// orientation and the 32-pixel controller X alignment for partial updates -
// come from firmware/esphome/e1003.yaml and the ESPHome it8951 component as
// behaviour references only. This is an independent ESP-IDF implementation;
// no GPL or AGPL code is copied.
#if defined(PAPERBOY_BOARD_E1003) && PAPERBOY_BOARD_E1003
#include "panel.h"

#include <cstring>
#include <initializer_list>

#include <driver/gpio.h>
#include <driver/spi_master.h>
#include <esp_err.h>
#include <esp_heap_caps.h>
#include <esp_log.h>
#include <esp_timer.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>

#include "board.h"
#include "proto.h"

namespace {

constexpr const char *TAG = "it8951";

// IT8951 commands (16-bit words in the controller's I80 command space).
constexpr uint16_t CMD_SYS_RUN = 0x0001;
constexpr uint16_t CMD_STANDBY = 0x0002;
constexpr uint16_t CMD_SLEEP = 0x0003;
constexpr uint16_t CMD_REG_RD = 0x0010;
constexpr uint16_t CMD_REG_WR = 0x0011;
constexpr uint16_t CMD_LD_IMG_AREA = 0x0021;
constexpr uint16_t CMD_LD_IMG_END = 0x0022;
constexpr uint16_t CMD_DPY_AREA = 0x0034;
constexpr uint16_t CMD_GET_DEV_INFO = 0x0302;
constexpr uint16_t CMD_VCOM = 0x0039;
constexpr uint16_t CMD_TEMP = 0x0040;

// IT8951 registers.
constexpr uint16_t REG_I80CPCR = 0x0004;  // host packed-write enable
constexpr uint16_t REG_LISAR = 0x0208;    // image buffer start address (+2 = high)
constexpr uint16_t REG_LUTAFSR = 0x1224;  // LUT engine status, 0 = idle
constexpr uint16_t REG_UP1SR = 0x1138;    // update param (+2 has 1 bpp mode bit)

// LD_IMG_AREA info word and waveform mode indices.
constexpr uint16_t PIXFMT_4BPP = 2;
constexpr uint16_t ENDIAN_B = 1;
constexpr uint16_t MODE_DU = 1;
constexpr uint16_t MODE_GC16 = 2;

// The ED103TC2 glass is physically mirrored in X. Rows stream reversed with
// swapped nibbles and controller rectangles use mirrored X coordinates.
constexpr bool EPD_MIRROR_X = true;

constexpr int64_t WAIT_READY_TIMEOUT_US = 3000LL * 1000;
constexpr int64_t WAIT_LUT_TIMEOUT_US = 30000LL * 1000;
// The settle time after SYS_RUN before any UST/LUT register is polled.
constexpr uint32_t SYS_RUN_SETTLE_MS = 10;
// Partial refresh snaps X to 32-pixel chunks in controller coordinates.
constexpr int PARTIAL_X_ALIGN = 32;

spi_device_handle_t g_cmd_spi = nullptr;
spi_device_handle_t g_data_spi = nullptr;
uint8_t *g_row_scratch = nullptr;
bool g_ready = false;
bool g_hung = false;
uint32_t g_img_buf_addr = 0;

void cs(int level) { gpio_set_level(static_cast<gpio_num_t>(PIN_EPD_CS), level); }

// Cut both panel rails and drive CS and reset low. Used for failures after
// power-up and before deep sleep, so the controller does not stay powered
// through its input ESD diodes.
void cut_panel_power() {
  gpio_set_level(static_cast<gpio_num_t>(PIN_EPD_CS), 0);
  gpio_set_level(static_cast<gpio_num_t>(PIN_EPD_RST), 0);
  gpio_set_level(static_cast<gpio_num_t>(PIN_EPD_EN), 0);
  gpio_set_level(static_cast<gpio_num_t>(PIN_EPD_VCC_EN), 0);
  g_ready = false;
}

bool wait_ready(const char *what) {
  if (g_hung) {
    return false;
  }
  const int64_t start = esp_timer_get_time();
  while (gpio_get_level(static_cast<gpio_num_t>(PIN_EPD_BUSY)) == 0) {
    if (esp_timer_get_time() - start > WAIT_READY_TIMEOUT_US) {
      ESP_LOGW(TAG, "HRDY timeout waiting for %s", what);
      pb_log("warn", std::string("IT8951 HRDY timeout: ") + what);
      g_hung = true;
      return false;
    }
    vTaskDelay(pdMS_TO_TICKS(1));
  }
  return true;
}

bool spi_tx_word(uint16_t word) {
  spi_transaction_t t = {};
  t.flags = SPI_TRANS_USE_TXDATA;
  t.length = 16;
  t.tx_data[0] = static_cast<uint8_t>(word >> 8);
  t.tx_data[1] = static_cast<uint8_t>(word & 0xFF);
  return spi_device_polling_transmit(g_cmd_spi, &t) == ESP_OK;
}

bool spi_rx_word(uint16_t &word) {
  spi_transaction_t t = {};
  t.flags = SPI_TRANS_USE_TXDATA | SPI_TRANS_USE_RXDATA;
  t.length = 16;
  t.tx_data[0] = 0;
  t.tx_data[1] = 0;
  if (spi_device_polling_transmit(g_cmd_spi, &t) != ESP_OK) {
    return false;
  }
  word = static_cast<uint16_t>((t.rx_data[0] << 8) | t.rx_data[1]);
  return true;
}

bool write_cmd(uint16_t cmd) {
  cs(0);
  const bool ok = wait_ready("command preamble") && spi_tx_word(0x6000) &&
                  wait_ready("command") && spi_tx_word(cmd);
  cs(1);
  return ok;
}

bool write_data(uint16_t data) {
  cs(0);
  const bool ok = wait_ready("data preamble") && spi_tx_word(0x0000) &&
                  wait_ready("data") && spi_tx_word(data);
  cs(1);
  return ok;
}

bool read_data(uint16_t &value) {
  cs(0);
  bool ok = wait_ready("read preamble");
  if (ok) {
    ok = spi_tx_word(0x1000);
  }
  if (ok) {
    // Dummy word between the read preamble and the returned data.
    ok = spi_tx_word(0x0000);
  }
  if (ok) {
    ok = wait_ready("read data");
  }
  if (ok) {
    ok = spi_rx_word(value);
  }
  cs(1);
  return ok;
}

bool read_ndata(uint16_t *buf, int count) {
  cs(0);
  bool ok = wait_ready("read burst preamble") && spi_tx_word(0x1000) &&
            wait_ready("read burst dummy") && spi_tx_word(0x0000) && wait_ready("read burst");
  for (int i = 0; ok && i < count; i++) {
    ok = spi_rx_word(buf[i]);
  }
  cs(1);
  return ok;
}

bool send_cmd_args(uint16_t cmd, const uint16_t *args, int count) {
  if (!write_cmd(cmd)) {
    return false;
  }
  for (int i = 0; i < count; i++) {
    if (!write_data(args[i])) {
      return false;
    }
  }
  return true;
}

bool write_reg(uint16_t addr, uint16_t value) {
  return write_cmd(CMD_REG_WR) && write_data(addr) && write_data(value);
}

bool read_reg(uint16_t addr, uint16_t &value) {
  value = 0;
  return write_cmd(CMD_REG_RD) && write_data(addr) && read_data(value);
}

bool wait_lut_idle() {
  const int64_t start = esp_timer_get_time();
  for (;;) {
    uint16_t status = 0;
    if (!read_reg(REG_LUTAFSR, status)) {
      return false;
    }
    if (status == 0) {
      return true;
    }
    if (esp_timer_get_time() - start > WAIT_LUT_TIMEOUT_US) {
      ESP_LOGW(TAG, "LUTAFSR timeout waiting for panel refresh");
      return false;
    }
    vTaskDelay(pdMS_TO_TICKS(10));
  }
}

bool load_img_area_start(int x, int y, int w, int h) {
  if (!write_reg(static_cast<uint16_t>(REG_LISAR + 2),
                 static_cast<uint16_t>((g_img_buf_addr >> 16) & 0xFFFF)) ||
      !write_reg(REG_LISAR, static_cast<uint16_t>(g_img_buf_addr & 0xFFFF))) {
    return false;
  }
  uint16_t up1sr = 0;
  if (!read_reg(static_cast<uint16_t>(REG_UP1SR + 2), up1sr)) {
    return false;
  }
  if (!write_reg(static_cast<uint16_t>(REG_UP1SR + 2),
                 static_cast<uint16_t>(up1sr & ~(1U << 2)))) {  // 4 bpp mode
    return false;
  }
  const uint16_t info =
      static_cast<uint16_t>((ENDIAN_B << 8) | (PIXFMT_4BPP << 4));  // rotate 0
  const uint16_t args[5] = {info, static_cast<uint16_t>(x), static_cast<uint16_t>(y),
                            static_cast<uint16_t>(w), static_cast<uint16_t>(h)};
  return send_cmd_args(CMD_LD_IMG_AREA, args, 5);
}

bool display_area(int x, int y, int w, int h, uint16_t mode) {
  const uint16_t args[5] = {static_cast<uint16_t>(x), static_cast<uint16_t>(y),
                            static_cast<uint16_t>(w), static_cast<uint16_t>(h), mode};
  return send_cmd_args(CMD_DPY_AREA, args, 5);
}

bool read_dev_info(uint16_t info[20]) {
  std::memset(info, 0, 20 * sizeof(uint16_t));
  if (!write_cmd(CMD_GET_DEV_INFO)) {
    return false;
  }
  return read_ndata(info, 20);
}

void sanitize(const uint16_t *words, char out[17]) {
  for (int i = 0; i < 8; i++) {
    const uint8_t hi = static_cast<uint8_t>(words[i] >> 8);
    const uint8_t lo = static_cast<uint8_t>(words[i] & 0xFF);
    out[2 * i] = (hi >= 0x20 && hi < 0x7F) ? static_cast<char>(hi) : '.';
    out[2 * i + 1] = (lo >= 0x20 && lo < 0x7F) ? static_cast<char>(lo) : '.';
  }
  out[16] = 0;
}

void log_dev_info(const uint16_t info[20], const char *path) {
  char fw[17];
  char lut[17];
  sanitize(&info[4], fw);
  sanitize(&info[12], lut);
  ESP_LOGI(TAG, "dev (%s): %ux%u fw=\"%s\" lut=\"%s\" img_buf=0x%08X", path, info[0], info[1], fw, lut,
           static_cast<unsigned>(g_img_buf_addr));
}

bool read_vcom(uint16_t &value, const char *what) {
  if (!write_cmd(CMD_VCOM) || !write_data(0x0000) || !read_ndata(&value, 1)) {
    ESP_LOGE(TAG, "IT8951 VCOM %s read failed", what);
    return false;
  }
  return true;
}

bool write_vcom(uint16_t selector, uint16_t mv) {
  return write_cmd(CMD_VCOM) && write_data(selector) && write_data(mv);
}

bool set_vcom_and_temp() {
  bool vcom_ok = false;
  uint16_t readback = 0;
  if (write_vcom(EPD_VCOM_SELECTOR, EPD_VCOM_MV) &&
      read_vcom(readback, "primary read-back")) {
    if (readback == EPD_VCOM_MV) {
      vcom_ok = true;
      ESP_LOGI(TAG, "VCOM %u mV set with selector 0x%04X", readback, EPD_VCOM_SELECTOR);
    } else {
      ESP_LOGW(TAG, "VCOM selector 0x%04X read-back %u mV (wanted %u mV)", EPD_VCOM_SELECTOR,
               readback, EPD_VCOM_MV);
    }
  } else {
    ESP_LOGW(TAG, "VCOM write/read-back with selector 0x%04X failed", EPD_VCOM_SELECTOR);
  }
  if (!vcom_ok) {
    ESP_LOGW(TAG, "VCOM selector 0x%04X rejected; trying fallback 0x0001", EPD_VCOM_SELECTOR);
    if (write_vcom(0x0001, EPD_VCOM_MV) && read_vcom(readback, "fallback read-back")) {
      if (readback == EPD_VCOM_MV) {
        vcom_ok = true;
        ESP_LOGI(TAG, "VCOM %u mV set with fallback selector 0x0001", readback);
      } else {
        ESP_LOGE(TAG, "VCOM fallback selector 0x0001 read-back %u mV (wanted %u mV)", readback,
                 EPD_VCOM_MV);
      }
    } else {
      ESP_LOGE(TAG, "VCOM fallback selector 0x0001 write/read-back failed");
    }
  }
  if (!vcom_ok) {
    ESP_LOGE(TAG, "IT8951 VCOM setup failed: no selector read back %u mV; failing panel init",
             EPD_VCOM_MV);
    return false;
  }
  if (!write_reg(REG_I80CPCR, 0x0001)) {  // packed write for the image burst
    return false;
  }
  // Force the waveform LUT temperature (e1003.yaml forces 16 C; the preset's
  // 25 C leaves visibly worse grays and more ghosting).
  if (!write_cmd(CMD_TEMP) || !write_data(0x0001) || !write_data(EPD_FORCE_TEMP_C)) {
    return false;
  }
  return true;
}

bool sys_run_and_settle() {
  if (!write_cmd(CMD_SYS_RUN)) {
    return false;
  }
  vTaskDelay(pdMS_TO_TICKS(SYS_RUN_SETTLE_MS));
  return true;
}

bool attach_controller(uint16_t info[20], uint32_t first_off_ms) {
  bool attached = false;

  // Always power-cycle and reset the controller. A soft attach to a live
  // controller whose HRDY is high can leave a wedged IT8951 in place: it
  // answers GET_DEV_INFO, but the next paint times out at LD_IMG_END and each
  // later boot repeats the shortcut. The power cycle with a reset pulse
  // recovers both a live controller and a wedged one.
  for (int attempt = 0; !attached && attempt < 2; attempt++) {
    if (attempt > 0) {
      ESP_LOGW(TAG, "IT8951 still unresponsive; long power-off retry");
    }
    // Drive CS, reset and both rail enables low during the off window. High
    // lines keep the controller parasitically powered through its input ESD
    // diodes, so the controller never discharges.
    gpio_set_level(static_cast<gpio_num_t>(PIN_EPD_CS), 0);
    gpio_set_level(static_cast<gpio_num_t>(PIN_EPD_RST), 0);
    gpio_set_level(static_cast<gpio_num_t>(PIN_EPD_EN), 0);
    gpio_set_level(static_cast<gpio_num_t>(PIN_EPD_VCC_EN), 0);
    const uint32_t off_ms = attempt == 0 ? first_off_ms : 1500;
    if (off_ms > 0) {
      vTaskDelay(pdMS_TO_TICKS(off_ms));
    }
    // Power the rails with reset held low and CS deselected, so the rails
    // settle before the controller starts its ROM boot.
    gpio_set_level(static_cast<gpio_num_t>(PIN_EPD_EN), 1);
    gpio_set_level(static_cast<gpio_num_t>(PIN_EPD_VCC_EN), 1);
    gpio_set_level(static_cast<gpio_num_t>(PIN_EPD_CS), 1);
    vTaskDelay(pdMS_TO_TICKS(200));
    gpio_set_level(static_cast<gpio_num_t>(PIN_EPD_RST), 1);
    vTaskDelay(pdMS_TO_TICKS(10));
    g_hung = false;
    const bool ready = wait_ready("reset");
    const bool run = ready && sys_run_and_settle();
    const bool read = run && read_dev_info(info);
    const char *why = nullptr;
    if (!ready) {
      why = "HRDY";
    } else if (!run) {
      why = "SYS_RUN";
    } else if (!read) {
      why = "GET_DEV_INFO";
    } else if (info[0] != BOARD_WIDTH || info[1] != BOARD_HEIGHT) {
      why = "dimensions";
    } else {
      attached = true;
    }
    if (!attached) {
      pb_log("warn", std::string("IT8951 attach ") + std::to_string(attempt + 1) + " failed: " + why);
    }
  }
  if (!attached) pb_log("error", "IT8951 attach failed");
  return attached;
}

bool stream_region(const uint8_t *fb, int x0, int y, int w_px, int h) {
  const int seg = w_px / 2;
  if (seg <= 0 || seg > BOARD_FRAME_STRIDE || y < 0 || y + h > BOARD_HEIGHT || x0 < 0 ||
      x0 + w_px > BOARD_WIDTH || (x0 & 3) != 0 || (w_px & 3) != 0) {
    return false;
  }
  cs(0);
  bool ok = wait_ready("image data preamble") && spi_tx_word(0x0000) &&
            wait_ready("image data");
  for (int yy = y; ok && yy < y + h; yy++) {
    const uint8_t *row = fb + static_cast<size_t>(yy) * BOARD_FRAME_STRIDE + x0 / 2;
    if (EPD_MIRROR_X) {
      for (int i = 0; i < seg; i++) {
        const uint8_t b = row[i];
        g_row_scratch[seg - 1 - i] = static_cast<uint8_t>((b >> 4) | (b << 4));
      }
    } else {
      std::memcpy(g_row_scratch, row, static_cast<size_t>(seg));
    }
    spi_transaction_t t = {};
    t.length = static_cast<size_t>(seg) * 8;
    t.tx_buffer = g_row_scratch;
    if (spi_device_polling_transmit(g_data_spi, &t) != ESP_OK) {
      ok = false;
    }
  }
  cs(1);
  return ok;
}

bool ensure_running_and_idle() {
  if (!write_cmd(CMD_SYS_RUN)) {
    return false;
  }
  vTaskDelay(pdMS_TO_TICKS(SYS_RUN_SETTLE_MS));
  return wait_lut_idle();
}

bool paint_full(const uint8_t *fb) {
  if (!ensure_running_and_idle()) {
    ESP_LOGE(TAG, "IT8951 full GC16 refresh failed: ensure running");
    pb_log("warn", "paint fail: ensure running");
    return false;
  }
  if (!load_img_area_start(0, 0, BOARD_WIDTH, BOARD_HEIGHT)) {
    ESP_LOGE(TAG, "IT8951 full GC16 refresh failed: load image area");
    pb_log("warn", "paint fail: load image area");
    return false;
  }
  if (!stream_region(fb, 0, 0, BOARD_WIDTH, BOARD_HEIGHT)) {
    ESP_LOGE(TAG, "IT8951 full GC16 refresh failed: stream region");
    pb_log("warn", "paint fail: stream region");
    return false;
  }
  if (!write_cmd(CMD_LD_IMG_END)) {
    ESP_LOGE(TAG, "IT8951 full GC16 refresh failed: load image end");
    pb_log("warn", "paint fail: load image end");
    return false;
  }
  if (!display_area(0, 0, BOARD_WIDTH, BOARD_HEIGHT, MODE_GC16)) {
    ESP_LOGE(TAG, "IT8951 full GC16 refresh failed: display area");
    pb_log("warn", "paint fail: display area");
    return false;
  }
  if (!wait_lut_idle()) {
    ESP_LOGE(TAG, "IT8951 full GC16 refresh failed: wait LUT idle");
    pb_log("warn", "paint fail: wait LUT idle");
    return false;
  }
  write_cmd(CMD_STANDBY);
  return true;
}

bool paint_rect(const uint8_t *fb, int x, int y, int w, int h, bool du) {
  if (!g_ready || fb == nullptr) {
    return false;
  }
  int x0 = x < 0 ? 0 : x;
  int y0 = y < 0 ? 0 : y;
  int x1 = x + w > BOARD_WIDTH ? BOARD_WIDTH : x + w;
  int y1 = y + h > BOARD_HEIGHT ? BOARD_HEIGHT : y + h;
  if (x1 <= x0 || y1 <= y0) {
    return false;
  }
  if (!du && x0 == 0 && y0 == 0 && x1 == BOARD_WIDTH && y1 == BOARD_HEIGHT) {
    return paint_full(fb);
  }
  // IT8951 partial refresh snaps X to 32-pixel boundaries in CONTROLLER
  // coordinates (the panel source driver fetches 32-pixel chunks). With the
  // mirrored X axis the logical interval [x0, x1) maps to controller
  // [W - x1, W - x0). Align that controller interval, clamp its end to the
  // 1872-pixel panel edge, then map the result back to logical coordinates
  // for the framebuffer stream. 1872 is 16 mod 32, so a rectangle touching
  // the panel edge clamps at 1872 instead of extending past it; the alignment
  // still satisfies the 4-pixel/4 bpp load alignment.
  const int c0 = EPD_MIRROR_X ? (BOARD_WIDTH - x1) : x0;
  const int c1 = EPD_MIRROR_X ? (BOARD_WIDTH - x0) : x1;
  const int cx = c0 & ~(PARTIAL_X_ALIGN - 1);
  int c2 = (c1 + PARTIAL_X_ALIGN - 1) & ~(PARTIAL_X_ALIGN - 1);
  if (c2 > BOARD_WIDTH) {
    c2 = BOARD_WIDTH;
  }
  const int cw = c2 - cx;
  const int ax0 = EPD_MIRROR_X ? (BOARD_WIDTH - c2) : cx;
  const int ax1 = EPD_MIRROR_X ? (BOARD_WIDTH - cx) : c2;
  if (cw <= 0 || (ax0 & 3) != 0 || (ax1 & 3) != 0 || (cw & 3) != 0) {
    ESP_LOGE(TAG, "IT8951 partial rectangle alignment failed (logical %d..%d, controller %d+%d)",
             ax0, ax1, cx, cw);
    return false;
  }
  const int ah = y1 - y0;
  const uint16_t wave = du ? MODE_DU : MODE_GC16;
  if (!ensure_running_and_idle() || !load_img_area_start(cx, y0, cw, ah) ||
      !stream_region(fb, ax0, y0, cw, ah) || !write_cmd(CMD_LD_IMG_END) ||
      !display_area(cx, y0, cw, ah, wave) || !wait_lut_idle()) {
    ESP_LOGE(TAG, "IT8951 partial %s refresh failed", du ? "DU" : "GC16");
    return false;
  }
  write_cmd(CMD_STANDBY);
  ESP_LOGI(TAG, "partial %s (logical %d,%d %dx%d, controller %d,%d %dx%d)",
           du ? "DU" : "GC16", ax0, y0, cw, ah, cx, y0, cw, ah);
  return true;
}

bool start_controller(uint16_t info[20], uint32_t first_off_ms) {
  if (!attach_controller(info, first_off_ms)) {
    ESP_LOGE(TAG, "IT8951 init failed (dev info %ux%u)", info[0], info[1]);
    pb_log("error", "IT8951 attach failed");
    cut_panel_power();
    return false;
  }
  g_img_buf_addr = (static_cast<uint32_t>(info[3]) << 16) | info[2];
  log_dev_info(info, "init");
  if (!set_vcom_and_temp()) {
    ESP_LOGE(TAG, "IT8951 VCOM/temperature/packed-write setup failed");
    pb_log("error", "IT8951 vcom setup failed");
    cut_panel_power();
    return false;
  }
  return true;
}

bool reset_controller() {
  cut_panel_power();
  vTaskDelay(pdMS_TO_TICKS(50));
  uint16_t info[20] = {};
  if (!start_controller(info, 500)) {
    return false;
  }
  g_ready = true;
  return true;
}

}  // namespace

bool panel_init() {
  if (g_ready) {
    return true;
  }
  // Release any deep-sleep pad holds before configuring the panel pins.
  for (int pin : {PIN_EPD_CS, PIN_EPD_RST, PIN_EPD_EN, PIN_EPD_VCC_EN}) {
    gpio_hold_dis(static_cast<gpio_num_t>(pin));
  }
  if (g_row_scratch == nullptr) {
    g_row_scratch = static_cast<uint8_t *>(
        heap_caps_malloc(BOARD_FRAME_STRIDE, MALLOC_CAP_DMA | MALLOC_CAP_INTERNAL));
    if (g_row_scratch == nullptr) {
      ESP_LOGE(TAG, "IT8951 row scratch allocation failed");
      return false;
    }
  }

  gpio_config_t out = {};
  out.mode = GPIO_MODE_OUTPUT;
  out.pin_bit_mask = (1ULL << PIN_EPD_CS) | (1ULL << PIN_EPD_RST) | (1ULL << PIN_EPD_EN) |
                     (1ULL << PIN_EPD_VCC_EN);
  out.pull_up_en = GPIO_PULLUP_DISABLE;
  out.pull_down_en = GPIO_PULLDOWN_DISABLE;
  out.intr_type = GPIO_INTR_DISABLE;
  if (gpio_config(&out) != ESP_OK) {
    ESP_LOGE(TAG, "IT8951 control pin config failed");
    return false;
  }
  gpio_config_t in = {};
  in.mode = GPIO_MODE_INPUT;
  in.pin_bit_mask = 1ULL << PIN_EPD_BUSY;
  in.pull_up_en = GPIO_PULLUP_DISABLE;
  in.pull_down_en = GPIO_PULLDOWN_DISABLE;
  in.intr_type = GPIO_INTR_DISABLE;
  if (gpio_config(&in) != ESP_OK) {
    ESP_LOGE(TAG, "IT8951 busy pin config failed");
    return false;
  }
  // Safe off state: CS, reset and both panel rails low until SPI is up.
  gpio_set_level(static_cast<gpio_num_t>(PIN_EPD_CS), 0);
  gpio_set_level(static_cast<gpio_num_t>(PIN_EPD_RST), 0);
  gpio_set_level(static_cast<gpio_num_t>(PIN_EPD_EN), 0);
  gpio_set_level(static_cast<gpio_num_t>(PIN_EPD_VCC_EN), 0);

  if (g_cmd_spi == nullptr) {
    spi_bus_config_t bus_config = {};
    bus_config.mosi_io_num = PIN_EPD_MOSI;
    bus_config.miso_io_num = PIN_EPD_MISO;
    bus_config.sclk_io_num = PIN_EPD_CLK;
    bus_config.quadwp_io_num = -1;
    bus_config.quadhd_io_num = -1;
    bus_config.data4_io_num = -1;
    bus_config.data5_io_num = -1;
    bus_config.data6_io_num = -1;
    bus_config.data7_io_num = -1;
    bus_config.max_transfer_sz = BOARD_FRAME_STRIDE;
    esp_err_t err =
        spi_bus_initialize(static_cast<spi_host_device_t>(EPD_SPI_HOST), &bus_config, SPI_DMA_CH_AUTO);
    if (err != ESP_OK) {
      ESP_LOGE(TAG, "SPI2 init failed: %s", esp_err_to_name(err));
      return false;
    }
    spi_device_interface_config_t cmd_cfg = {};
    cmd_cfg.clock_speed_hz = EPD_SPI_CMD_HZ;
    cmd_cfg.mode = 0;
    cmd_cfg.spics_io_num = -1;  // manual CS framing of command/data preambles
    cmd_cfg.queue_size = 1;
    err = spi_bus_add_device(static_cast<spi_host_device_t>(EPD_SPI_HOST), &cmd_cfg, &g_cmd_spi);
    if (err != ESP_OK) {
      ESP_LOGE(TAG, "IT8951 SPI command device add failed: %s", esp_err_to_name(err));
      return false;
    }

    spi_device_interface_config_t data_cfg = cmd_cfg;
    data_cfg.clock_speed_hz = EPD_SPI_DATA_HZ;
    err = spi_bus_add_device(static_cast<spi_host_device_t>(EPD_SPI_HOST), &data_cfg, &g_data_spi);
    if (err != ESP_OK) {
      ESP_LOGE(TAG, "IT8951 SPI data device add failed: %s", esp_err_to_name(err));
      return false;
    }
  }

  uint16_t info[20] = {};
  // The rails are already off from deep sleep and board_init's settle window.
  if (!start_controller(info, 0)) {
    return false;
  }
  ESP_LOGI(TAG, "IT8951 ready: %dx%d 4bpp (16 levels), GC16 full/partial, cmd %d MHz data %d MHz",
           BOARD_WIDTH, BOARD_HEIGHT, EPD_SPI_CMD_HZ / 1000000, EPD_SPI_DATA_HZ / 1000000);
  g_ready = true;
  return true;
}

void panel_set_temperature(float temperature_c) {
  // The E1003 waveform temperature is forced to 16 C (e1003.yaml
  // force_temperature: 16, also Seeed's driver); the SHT4x reading is for the
  // Paperboy dashboard, not the IT8951 LUT selection.
  (void)temperature_c;
}

void panel_sleep() {
  if (!g_ready) {
    return;
  }
  if (!write_cmd(CMD_SLEEP)) {
    ESP_LOGW(TAG, "IT8951 sleep command failed");
  }
  vTaskDelay(pdMS_TO_TICKS(10));
  cut_panel_power();
  ESP_LOGI(TAG, "IT8951 sleep, panel rails off");
}

bool panel_paint_gray16(const uint8_t *fb) {
  if (fb == nullptr) {
    return false;
  }
  if (!g_ready && !reset_controller()) {
    return false;
  }
  if (paint_full(fb)) {
    return true;
  }
  ESP_LOGW(TAG, "IT8951 paint failed; resetting controller and retrying");
  pb_log("warn", "panel refresh failed; resetting IT8951");
  if (!reset_controller()) {
    pb_log("error", "IT8951 reset failed");
    return false;
  }
  return paint_full(fb);
}

bool panel_paint_gray16_rect(const uint8_t *fb, int x, int y, int w, int h) {
  if (!g_ready || fb == nullptr) {
    return false;
  }
  return paint_rect(fb, x, y, w, h, false);
}

bool panel_paint_gray16_rect_du(const uint8_t *fb, int x, int y, int w, int h) {
  if (!g_ready || fb == nullptr) {
    return false;
  }
  return paint_rect(fb, x, y, w, h, true);
}

bool panel_has_settings() { return false; }
PanelSettings panel_default_settings() { return PanelSettings{}; }
bool panel_apply_settings(const PanelSettings &) { return false; }
#endif  // PAPERBOY_BOARD_E1003
