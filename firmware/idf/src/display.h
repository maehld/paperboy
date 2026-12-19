// SSD1677 gray4 panel through the vendored Seeed seeed_epaper component.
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
// rotation = (compiled 180 + server rotation) % 360. Returns DoesNotFit for
// dimensions that do not match the rotated display and NotQoi for a stream
// that is not a complete QOI image. The panel is not touched on failure.
DecodeResult display_decode_qoi(const uint8_t *data, size_t len, int total_rotation);

// Rotates a raw 2bpp gray4 page frame (page orientation) into the panel
// buffer. Returns DoesNotFit for a wrong byte count.
DecodeResult display_decode_raw(const uint8_t *data, size_t len, int total_rotation);

// Decodes a QOI overlay in page orientation into the 48,000-byte 1-bpp mono
// buffer with the ordered dither and rotation = (compiled 180 + server
// rotation) % 360. The panel is not touched on failure.
DecodeResult display_decode_qoi_mono(const uint8_t *data, size_t len, int total_rotation);

// Decodes a QOI overlay patch into the mono buffer at x/y without clearing the
// rest. Validates the patch bounds and QOI dimensions against the rotated page.
DecodeResult display_decode_qoi_mono_patch(const uint8_t *data, size_t len, int total_rotation, int x, int y, int width,
                                           int height);

// Drives a full mono refresh of the mono buffer from the panel top-left. Resets
// the partial hygiene counter on success.
bool display_paint_mono_full();

// Drives one partial mono refresh over the union of decoded patches. Before a
// baseline full refresh or after BOARD_MONO_PARTIAL_LIMIT partials it performs
// a full mono refresh instead.
bool display_paint_mono_partial();

// Diagnostic/setup screen and OTA update screen, drawn in the compiled
// orientation with the 5x7 font. Clears the shown hash on success.
bool display_show_text(const std::string &text);

// Bring-up selftest: color bars, then a four-level ramp/ghost pattern.
bool display_run_selftest();

uint8_t *display_panel_buffer();
