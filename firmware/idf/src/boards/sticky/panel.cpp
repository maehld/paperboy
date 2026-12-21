// Seeed reTerminal Sticky panel backend: SSD1677/SSD2677 gray4 and mono
// through the vendored MIT seeed_epaper component.
#if defined(PAPERBOY_BOARD_STICKY) && PAPERBOY_BOARD_STICKY
#include "panel.h"

#include <cmath>
#include <cstring>

#include <driver/gpio.h>
#include <driver/spi_master.h>
#include <esp_log.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>

#include "board.h"
#include "epaper_panel.h"

namespace {

constexpr const char *TAG = "panel";

seeed_epaper_panel_handle_t g_panel = nullptr;
spi_device_handle_t g_spi = nullptr;
bool g_spi_bus_initialized = false;
float g_temperature_c = NAN;
bool g_temperature_valid = false;

}  // namespace

bool panel_init() {
  if (g_panel != nullptr) {
    return true;
  }
  esp_err_t err = gpio_set_level(static_cast<gpio_num_t>(PIN_EPD_EN), 1);
  if (err != ESP_OK) {
    ESP_LOGE(TAG, "display power enable failed");
    return false;
  }
  vTaskDelay(pdMS_TO_TICKS(100));

  if (!g_spi_bus_initialized) {
    spi_bus_config_t bus_config = {};
    bus_config.mosi_io_num = PIN_EPD_MOSI;
    bus_config.miso_io_num = PIN_EPD_MISO;
    bus_config.sclk_io_num = PIN_EPD_CLK;
    bus_config.quadwp_io_num = -1;
    bus_config.quadhd_io_num = -1;
    // Every unused SPI data pin must be -1; GPIO0 is the sensor I2C clock.
    bus_config.data4_io_num = -1;
    bus_config.data5_io_num = -1;
    bus_config.data6_io_num = -1;
    bus_config.data7_io_num = -1;
    bus_config.max_transfer_sz = BOARD_WIDTH * BOARD_HEIGHT / 8;
    err = spi_bus_initialize(static_cast<spi_host_device_t>(EPD_SPI_HOST), &bus_config, SPI_DMA_CH_AUTO);
    if (err != ESP_OK) {
      ESP_LOGE(TAG, "SPI2 init failed: %s", esp_err_to_name(err));
      return false;
    }
    g_spi_bus_initialized = true;
  }

  spi_device_interface_config_t dev_config = {};
  dev_config.clock_speed_hz = EPD_SPI_HZ;
  dev_config.mode = 0;
  dev_config.spics_io_num = PIN_EPD_CS;
  dev_config.flags = SPI_DEVICE_HALFDUPLEX | SPI_DEVICE_3WIRE;
  dev_config.queue_size = 4;
  err = spi_bus_add_device(static_cast<spi_host_device_t>(EPD_SPI_HOST), &dev_config, &g_spi);
  if (err != ESP_OK) {
    ESP_LOGE(TAG, "SPI2 add panel device failed: %s", esp_err_to_name(err));
    return false;
  }

  seeed_epaper_panel_config_t panel_config = {};
  panel_config.spi_handle = g_spi;
  panel_config.pin_cs = static_cast<gpio_num_t>(PIN_EPD_CS);
  panel_config.pin_dc = static_cast<gpio_num_t>(PIN_EPD_DC);
  panel_config.pin_rst = static_cast<gpio_num_t>(PIN_EPD_RST);
  panel_config.pin_busy = static_cast<gpio_num_t>(PIN_EPD_BUSY);
  panel_config.pin_enable = GPIO_NUM_NC;
  panel_config.busy_timeout_ms = 30000;
  panel_config.reset_low_ms = 20;
  panel_config.reset_high_ms = 10;
  panel_config.busy_level = 0;
  panel_config.busy_level_valid = true;
  panel_config.enable_level = 1;
  panel_config.enable_level_valid = true;
  panel_config.manual_cs = false;
  panel_config.mirror_x = true;
  err = seeed_epaper_new_panel(SEEED_EPAPER_PANEL_SSD1677, &panel_config, &g_panel);
  if (err != ESP_OK) {
    ESP_LOGE(TAG, "e-paper panel init failed: %s", esp_err_to_name(err));
    return false;
  }
  seeed_epaper_panel_model_t model = SEEED_EPAPER_PANEL_SSD1677;
  seeed_epaper_panel_get_model(g_panel, &model);
  ESP_LOGI(TAG, "e-paper controller: %s, %dx%d gray4, buffer %u KiB in PSRAM",
           model == SEEED_EPAPER_PANEL_SSD2677 ? "SSD2677" : "SSD1677", BOARD_WIDTH, BOARD_HEIGHT,
           static_cast<unsigned>(BOARD_FRAME_BYTES / 1024));
  if (g_temperature_valid) {
    seeed_epaper_panel_set_external_temperature(g_panel, g_temperature_c);
  }
  return true;
}

void panel_set_temperature(float temperature_c) {
  g_temperature_c = temperature_c;
  g_temperature_valid = true;
  if (g_panel != nullptr) {
    seeed_epaper_panel_set_external_temperature(g_panel, temperature_c);
  }
}

void panel_sleep() {
  if (g_panel == nullptr) {
    return;
  }
  const esp_err_t err = seeed_epaper_panel_sleep(g_panel);
  if (err != ESP_OK) {
    ESP_LOGW(TAG, "panel sleep failed: %s", esp_err_to_name(err));
  }
}

bool panel_paint_gray4(const uint8_t *fb) {
  if (g_panel == nullptr || fb == nullptr) {
    return false;
  }
  const seeed_epaper_area_t full {0, 0, BOARD_WIDTH, BOARD_HEIGHT};
  esp_err_t err = seeed_epaper_panel_write_bitmap_gray4(g_panel, &full, fb, BOARD_FRAME_STRIDE);
  if (err == ESP_OK) {
    err = seeed_epaper_panel_commit(g_panel, &full, SEEED_EPAPER_REFRESH_GRAY4);
  }
  if (err != ESP_OK) {
    ESP_LOGE(TAG, "panel refresh failed: %s", esp_err_to_name(err));
    return false;
  }
  return true;
}

bool panel_paint_mono_full(const uint8_t *fb) {
  if (g_panel == nullptr || fb == nullptr) {
    return false;
  }
  const seeed_epaper_area_t full {0, 0, BOARD_WIDTH, BOARD_HEIGHT};
  const esp_err_t err = seeed_epaper_panel_refresh_area(
      g_panel, &full, fb, BOARD_MONO_STRIDE, SEEED_EPAPER_PIXEL_FORMAT_MONO1_MSB, SEEED_EPAPER_REFRESH_FULL);
  if (err != ESP_OK) {
    ESP_LOGE(TAG, "mono panel refresh failed: %s", esp_err_to_name(err));
    return false;
  }
  return true;
}

bool panel_paint_mono_partial(const uint8_t *crop, int row_bytes, int x, int y, int width, int height) {
  if (g_panel == nullptr || crop == nullptr || row_bytes <= 0 || width <= 0 || height <= 0) {
    return false;
  }
  const seeed_epaper_area_t area {static_cast<uint16_t>(x), static_cast<uint16_t>(y),
                                  static_cast<uint16_t>(width), static_cast<uint16_t>(height)};
  const esp_err_t err = seeed_epaper_panel_refresh_area(
      g_panel, &area, crop, static_cast<size_t>(row_bytes), SEEED_EPAPER_PIXEL_FORMAT_MONO1_MSB,
      SEEED_EPAPER_REFRESH_PARTIAL);
  if (err != ESP_OK) {
    ESP_LOGE(TAG, "mono partial refresh failed: %s", esp_err_to_name(err));
    return false;
  }
  return true;
}

bool panel_has_settings() { return false; }
PanelSettings panel_default_settings() { return PanelSettings{}; }
bool panel_apply_settings(const PanelSettings &) { return false; }
#endif  // PAPERBOY_BOARD_STICKY
