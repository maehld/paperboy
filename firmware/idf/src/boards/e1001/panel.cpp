// Seeed reTerminal E1001 panel backend: GDEY075T7 (UC8179) 800x480 gray4 and
// full/partial mono overlay refresh through the vendored seeed_epaper component.
#if defined(PAPERBOY_BOARD_E1001) && PAPERBOY_BOARD_E1001
#include "panel.h"

#include <cmath>

#include <driver/gpio.h>
#include <driver/spi_master.h>
#include <esp_log.h>

#include "board.h"
#include "epaper_panel.h"

namespace {

constexpr const char *TAG = "panel";

seeed_epaper_panel_handle_t g_panel = nullptr;
spi_device_handle_t g_spi = nullptr;
bool g_spi_bus_initialized = false;
float g_temperature_c = NAN;
bool g_temperature_valid = false;
PanelSettings g_settings;

seeed_epaper_uc8179_lut_mode_t driver_lut_mode(PanelLutMode mode) {
  return mode == PanelLutMode::Otp ? SEEED_EPAPER_UC8179_LUT_OTP : SEEED_EPAPER_UC8179_LUT_REGISTER;
}

}  // namespace

bool panel_init() {
  if (g_panel != nullptr) {
    return true;
  }
  if (!g_spi_bus_initialized) {
    spi_bus_config_t bus_config = {};
    bus_config.mosi_io_num = PIN_EPD_MOSI;
    bus_config.miso_io_num = PIN_EPD_MISO;
    bus_config.sclk_io_num = PIN_EPD_CLK;
    bus_config.quadwp_io_num = -1;
    bus_config.quadhd_io_num = -1;
    // Every unused SPI data pin must be -1; GPIO0 is not an SPI pin here.
    bus_config.data4_io_num = -1;
    bus_config.data5_io_num = -1;
    bus_config.data6_io_num = -1;
    bus_config.data7_io_num = -1;
    bus_config.max_transfer_sz = BOARD_WIDTH * BOARD_HEIGHT / 8;
    const esp_err_t err =
        spi_bus_initialize(static_cast<spi_host_device_t>(EPD_SPI_HOST), &bus_config, SPI_DMA_CH_AUTO);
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
  esp_err_t err = spi_bus_add_device(static_cast<spi_host_device_t>(EPD_SPI_HOST), &dev_config, &g_spi);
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
  // The panel drives active-low BUSY; e1001.yaml enables its internal pull-up.
  panel_config.busy_level = 0;
  panel_config.busy_level_valid = true;
  panel_config.enable_level = 1;
  panel_config.enable_level_valid = true;
  panel_config.manual_cs = false;
  panel_config.mirror_x = false;
  err = seeed_epaper_new_panel(SEEED_EPAPER_PANEL_UC8179, &panel_config, &g_panel);
  if (err != ESP_OK) {
    ESP_LOGE(TAG, "UC8179 panel init failed: %s", esp_err_to_name(err));
    return false;
  }
  err = seeed_epaper_panel_set_uc8179_options(
      g_panel, g_settings.invert_colors, driver_lut_mode(g_settings.gray4_lut_mode),
      driver_lut_mode(g_settings.mono_lut_mode));
  if (err != ESP_OK) {
    ESP_LOGE(TAG, "UC8179 panel settings failed: %s", esp_err_to_name(err));
    return false;
  }
  ESP_LOGI(TAG, "UC8179 settings: invert=%d gray4_lut=%s mono_lut=%s",
           g_settings.invert_colors ? 1 : 0,
           g_settings.gray4_lut_mode == PanelLutMode::Otp ? "otp" : "register",
           g_settings.mono_lut_mode == PanelLutMode::Otp ? "otp" : "register");
  // The vendored component configures BUSY as a floating input. The E1001
  // board pulls GPIO13 up so the active-low BUSY signal idles high. The
  // component sets input mode again at reset, so enable the pull-up here
  // before the first driver init/refresh.
  err = gpio_set_pull_mode(static_cast<gpio_num_t>(PIN_EPD_BUSY), GPIO_PULLUP_ONLY);
  if (err != ESP_OK) {
    ESP_LOGE(TAG, "UC8179 busy pull-up config failed: %s", esp_err_to_name(err));
    return false;
  }
  ESP_LOGI(TAG, "e-paper controller: UC8179, %dx%d gray4, buffer %u KiB in PSRAM", BOARD_WIDTH, BOARD_HEIGHT,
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
    // Kept for interface parity with Sticky; the vendored UC8179 register-LUT
    // path does not consume the external temperature value.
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
  if (g_panel == nullptr || crop == nullptr || row_bytes <= 0 || x < 0 || y < 0 || width <= 0 ||
      height <= 0 || x + width > BOARD_WIDTH || y + height > BOARD_HEIGHT) {
    ESP_LOGW(TAG, "invalid partial mono refresh rectangle");
    return false;
  }
  const seeed_epaper_area_t area {static_cast<uint16_t>(x), static_cast<uint16_t>(y),
                                  static_cast<uint16_t>(width), static_cast<uint16_t>(height)};
  const esp_err_t err = seeed_epaper_panel_refresh_area(
      g_panel, &area, crop, static_cast<size_t>(row_bytes), SEEED_EPAPER_PIXEL_FORMAT_MONO1_MSB,
      SEEED_EPAPER_REFRESH_PARTIAL);
  if (err != ESP_OK) {
    ESP_LOGE(TAG, "partial mono panel refresh failed: %s", esp_err_to_name(err));
    return false;
  }
  return true;
}

bool panel_has_settings() { return true; }
PanelSettings panel_default_settings() { return PanelSettings{}; }

bool panel_apply_settings(const PanelSettings &settings) {
  g_settings = settings;
  if (g_panel == nullptr) {
    return true;
  }
  return seeed_epaper_panel_set_uc8179_options(
             g_panel, settings.invert_colors, driver_lut_mode(settings.gray4_lut_mode),
             driver_lut_mode(settings.mono_lut_mode)) == ESP_OK;
}
#endif  // PAPERBOY_BOARD_E1001
