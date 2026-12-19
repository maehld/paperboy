// Gray4 e-paper panel through the vendored Seeed seeed_epaper component:
// SSD1677/SSD2677 on Sticky, UC8179 on E1001.
#pragma once

#include <cstddef>
#include <cstdint>
#include <string>

enum class DecodeResult {
  Ok = 0,
  NotQoi,
  DoesNotFit,
  RawSize,
};

bool display_init();
bool display_ready();
void display_set_temperature(float temperature_c);
void display_sleep();

// Writes the 96 KiB panel buffer (2bpp gray4, 800x480, stride 200) and drives
// the gray4 refresh. Returns true when the panel finished the refresh.
bool display_paint_panel();

// Decodes a QOI page in page orientation into the panel buffer with
// rotation = (board compiled rotation + server rotation) % 360 (Sticky 180,
// E1001 0). Returns DoesNotFit for dimensions that do not match the rotated
// display and NotQoi for a stream that is not a complete QOI image. The panel
// is not touched on failure.
DecodeResult display_decode_qoi(const uint8_t *data, size_t len, int total_rotation);

// Rotates a raw 2bpp gray4 page frame (page orientation) into the panel
// buffer. Returns DoesNotFit for a wrong byte count.
DecodeResult display_decode_raw(const uint8_t *data, size_t len, int total_rotation);

// Diagnostic/setup screen and OTA update screen, drawn in the compiled
// orientation with the 5x7 font. Clears the shown hash on success.
bool display_show_text(const std::string &text);

// Bring-up selftest: color bars, then a four-level ramp/ghost pattern.
bool display_run_selftest();

uint8_t *display_panel_buffer();
