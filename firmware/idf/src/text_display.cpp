// Text-display implementation of display.h for the esp32-lcd2004 board. The
// shared text model lives in core/text.cpp; this file maps rows to HD44780
// bytes and draws them through the board text panel.
#include "display.h"

#include <algorithm>
#include <atomic>
#include <cstring>
#include <string>
#include <vector>

#include <esp_log.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>

#include "board.h"
#include "proto.h"
#include "text.h"
#include "text_panel.h"
#include "text_panel_settings.h"
#include "version.h"

namespace {

constexpr const char *TAG = "display";

bool g_ready = false;
bool g_last_valid = false;
uint8_t g_last_rows[BOARD_TEXT_ROWS][BOARD_TEXT_COLUMNS];
std::atomic<bool> g_panel_settings_pending {false};

void paint_rows(const uint8_t rows[BOARD_TEXT_ROWS][BOARD_TEXT_COLUMNS]) {
  if (!g_ready || !text_panel_ready()) {
    return;
  }
  for (int row = 0; row < BOARD_TEXT_ROWS; row++) {
    if (!g_last_valid || std::memcmp(g_last_rows[row], rows[row], BOARD_TEXT_COLUMNS) != 0) {
      text_panel_draw_row(row, rows[row], BOARD_TEXT_COLUMNS);
      std::memcpy(g_last_rows[row], rows[row], BOARD_TEXT_COLUMNS);
    }
  }
  g_last_valid = true;
}

void draw_rows(const std::vector<std::string> &utf8_rows) {
  if (!g_ready || !text_panel_ready()) {
    return;
  }
  uint8_t rows[BOARD_TEXT_ROWS][BOARD_TEXT_COLUMNS];
  for (int row = 0; row < BOARD_TEXT_ROWS; row++) {
    const std::string source = row < static_cast<int>(utf8_rows.size()) ? utf8_rows[row] : std::string();
    const std::string mapped = pb_hd44780(source);
    for (int col = 0; col < BOARD_TEXT_COLUMNS; col++) {
      rows[row][col] = col < static_cast<int>(mapped.size()) ? static_cast<uint8_t>(mapped[col]) : ' ';
    }
  }
  paint_rows(rows);
}

void show_message(const std::string &text) {
  const std::vector<std::string> lines =
      pb_text_wrap_message(text, BOARD_TEXT_COLUMNS, BOARD_TEXT_ROWS);
  std::string joined;
  for (size_t i = 0; i < lines.size(); i++) {
    if (i > 0) {
      joined += '\n';
    }
    joined += lines[i];
  }
  pb_text_show_message(joined);
  display_text_draw();
}

}  // namespace

bool display_init() {
  if (g_ready) {
    return true;
  }
  g_ready = text_panel_init();
  g_last_valid = false;
  return g_ready;
}

bool display_ready() { return g_ready && text_panel_ready(); }

void display_set_temperature(float temperature_c) { (void) temperature_c; }

void display_sleep() {}

bool display_text_draw() {
  if (!display_ready()) {
    return false;
  }
  uint8_t rows[BOARD_TEXT_ROWS][BOARD_TEXT_COLUMNS];
  for (int row = 0; row < BOARD_TEXT_ROWS; row++) {
    const std::string source = pb_text_row(row, BOARD_TEXT_COLUMNS);
    const std::string mapped = pb_hd44780(source);
    for (int col = 0; col < BOARD_TEXT_COLUMNS; col++) {
      rows[row][col] = col < static_cast<int>(mapped.size()) ? static_cast<uint8_t>(mapped[col]) : ' ';
    }
  }
  paint_rows(rows);
  return true;
}

bool display_save_text_panel_settings(const TextPanelSettings &settings) {
  if (!text_panel_settings_save(settings)) {
    return false;
  }
  g_panel_settings_pending.store(true);
  return true;
}

bool display_pending_text_panel_settings() { return g_panel_settings_pending.load(); }

bool display_apply_text_panel_settings() {
  g_panel_settings_pending.store(false);
  g_last_valid = false;
  g_ready = text_panel_reload();
  if (!g_ready) {
    return false;
  }
  return display_text_draw();
}

bool display_show_splash() {
  if (!display_ready()) {
    return false;
  }
  pb_clear_shown();
  show_message(std::string("Paperboy\nv") + PAPERBOY_FW_VERSION + "\nstarting ...");
  return true;
}

bool display_show_setup(const std::string &text) {
  if (!display_ready()) {
    return false;
  }
  pb_clear_shown();
  show_message(text);
  return true;
}

bool display_show_setup_wifi(const std::string &hotspot, const std::string &address,
                             const std::string &web_code, const std::string &mac, bool slow) {
  (void) mac;
  std::string text = "Setup: join Wi-Fi\n" + hotspot + "\n" + address + "\n";
  if (slow) {
    text += "Retry 5m " + web_code;
  } else {
    text += "Code " + web_code;
  }
  return display_show_setup(text);
}

bool display_show_setup_url(const std::string &address, const std::string &ssid,
                            const std::string &web_code, const std::string &mac, bool slow) {
  (void) ssid;
  (void) mac;
  std::string text = "Setup: open\n" + address + "\nPaperboy URL\n";
  if (slow) {
    text += "Retry 5m " + web_code;
  } else {
    text += "Code " + web_code;
  }
  return display_show_setup(text);
}

bool display_show_setup_pairing(const std::string &code, const std::string &web_code,
                                const std::string &mac, bool slow) {
  (void) mac;
  std::string text = "Pairing code:\n" + code + "\nWeb code " + web_code;
  if (slow) {
    text += "\nRetry 5m";
  }
  return display_show_setup(text);
}

bool display_show_update(const std::string &version) {
  if (!display_ready()) {
    return false;
  }
  pb_clear_shown();
  show_message("Installing update\nv" + version + "\nDo not power off");
  return true;
}

bool display_run_selftest() {
  if (!display_ready()) {
    return false;
  }
  const std::vector<std::string> rows = {
      "PAPERBOY LCD2004",
      "SELFTEST 20x4",
      "äöüß °µ ←→↑↓",
      "✓ ABCDEFGHIJKLMNOPQR",
  };
  draw_rows(rows);
  ESP_LOGI(TAG, "selftest esp32-lcd2004: 20x4 rows and CGRAM glyphs");
  pb_clear_shown();
  text_panel_set_backlight(false);
  vTaskDelay(pdMS_TO_TICKS(300));
  text_panel_set_backlight(true);
  return true;
}

// The esp32-lcd2004 has no image panel, panel settings or overlay path. The
// shared image code is not called on this board; these stubs satisfy display.h.
bool display_panel_settings_supported() { return false; }
PanelSettings display_panel_settings() { return PanelSettings{}; }
bool display_save_panel_settings(const PanelSettings &settings) {
  (void) settings;
  return false;
}
bool display_set_panel_settings(const PanelSettings &settings) {
  (void) settings;
  return false;
}
void display_clear_pending_settings_repaint() {}
bool display_pending_settings_repaint() { return false; }
bool display_apply_settings_and_repaint() { return false; }
bool display_paint_panel() { return false; }

DecodeResult display_decode_qoi(const uint8_t *data, size_t len, int total_rotation) {
  (void) data;
  (void) len;
  (void) total_rotation;
  return DecodeResult::NotQoi;
}

DecodeResult display_decode_qoi_overlay(const uint8_t *data, size_t len, int total_rotation) {
  (void) data;
  (void) len;
  (void) total_rotation;
  return DecodeResult::NotQoi;
}

DecodeResult display_decode_qoi_patch(const uint8_t *data, size_t len, int total_rotation, int x, int y, int width,
                                      int height) {
  (void) data;
  (void) len;
  (void) total_rotation;
  (void) x;
  (void) y;
  (void) width;
  (void) height;
  return DecodeResult::NotQoi;
}

bool display_paint_overlay_full() { return false; }
bool display_paint_overlay_partial() { return false; }
