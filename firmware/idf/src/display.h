// Shared image-display layer: QOI decode, rotation, overlays, text screens and
// selftest. The hardware panel backend lives in boards/<board>/.
#pragma once

#include <cstddef>
#include <cstdint>
#include <string>

#include "panel.h"
#include "text_panel_settings.h"

enum class DecodeResult {
  Ok = 0,
  NotQoi,
  DoesNotFit,
};

bool display_init();
bool display_ready();
void display_set_temperature(float temperature_c);
void display_sleep();

// Runtime panel settings (ADR 0087), persisted in NVS on the E1001.
bool display_panel_settings_supported();
PanelSettings display_panel_settings();
bool display_save_panel_settings(const PanelSettings &settings);
// Applies panel settings from the sync answer (ADR 0241). Saves and applies
// them when they differ from the stored values and schedules a repaint.
bool display_set_panel_settings(const PanelSettings &settings);
void display_clear_pending_settings_repaint();
bool display_pending_settings_repaint();
bool display_apply_settings_and_repaint();

// Writes the 96 KiB gray4 panel buffer on Sticky and E1001 or the 1.3 MiB
// gray16 panel buffer on E1003 and drives the full refresh. Returns true when
// the panel finished the refresh.
bool display_paint_panel();

// Decodes a QOI page in page orientation into the panel buffer with
// rotation = (compiled board rotation + server rotation) % 360. Returns
// DoesNotFit for dimensions that do not match the rotated display and NotQoi
// for a stream that is not a complete QOI image. The panel is not touched on
// failure.
DecodeResult display_decode_qoi(const uint8_t *data, size_t len, int total_rotation);

// Decodes a full expose overlay in page orientation with the same rotation.
// Sticky and E1001 convert it to the 1 bpp mono buffer with the ordered
// dither; E1003 decodes the 16-level overlay into its persistent gray16 panel
// buffer (ADR 0229). The panel is not touched on failure.
DecodeResult display_decode_qoi_overlay(const uint8_t *data, size_t len, int total_rotation);

// Decodes one expose overlay patch opaquely at x/y in page coordinates with
// the same rotation. Sticky dithers into the mono buffer; E1003 writes the
// 16-level pixels into the persistent gray16 panel buffer. Validates the patch
// bounds and QOI dimensions against the rotated page.
DecodeResult display_decode_qoi_patch(const uint8_t *data, size_t len, int total_rotation, int x, int y,
                                      int width, int height);

// Drives a full overlay refresh from the overlay buffer. On E1003 this is a
// full GC16 refresh of the persistent gray16 page buffer.
bool display_paint_overlay_full();

// Drives one partial overlay refresh over the union of decoded patches.
// Sticky uses a partial mono refresh (with an 8-pixel aligned crop and a full
// refresh after BOARD_PARTIAL_LIMIT partials); E1003 uses one partial GC16
// rectangle of the persistent gray16 buffer (with a full GC16 clean after
// BOARD_PARTIAL_LIMIT partials, ADR 0229).
bool display_paint_overlay_partial();

// Status screens of the own firmware, drawn in the compiled orientation with
// the lockup of docs/logo and the faces of ADR 0098. Each clears the shown hash
// on success.
bool display_show_splash();
bool display_show_setup(const std::string &text);
// Onboarding setup screens: Wi-Fi hotspot and portal address, device web
// address without a Paperboy URL, and the six-character pairing code. Each
// shows the device web code and keeps the header lockup, version and a quiet
// footer with the MAC.
bool display_show_setup_wifi(const std::string &hotspot, const std::string &address,
                             const std::string &web_code, const std::string &mac, bool slow);
bool display_show_setup_url(const std::string &address, const std::string &ssid,
                            const std::string &web_code, const std::string &mac, bool slow);
bool display_show_setup_pairing(const std::string &code, const std::string &web_code,
                                const std::string &mac, bool slow);
bool display_show_update(const std::string &version);

// Text panel boards (esp32-lcd2004): draw the current shared text model to the
// panel. The I2C pins and address are stored in NVS and applied by the main
// task without a reboot.
bool display_text_draw();
bool display_save_text_panel_settings(const TextPanelSettings &settings);
bool display_pending_text_panel_settings();
bool display_apply_text_panel_settings();

// Bring-up selftest: Sticky and E1001 paint color bars and a four-level
// ramp/ghost pattern; E1003 paints a 16-level ramp, ghost pattern and partial
// rectangles; LCD2004 paints its rows and CGRAM glyphs.
bool display_run_selftest();
