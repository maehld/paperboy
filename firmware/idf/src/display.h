// Panel framebuffer, QOI/raw decode, rotation, text screens and selftest.
// The panel hardware driver lives in panel_sticky.cpp or panel_e1003.cpp.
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

// Partial update waveform policy. Auto and GC16 use the 16-level GC16
// waveform on the E1003; DU is an explicit fast two-level refresh for callers
// that know the rectangle is binary and accept ghosting.
enum class DisplayRefreshMode {
  Auto = 0,
  GC16,
  DU,
};

bool display_init();
bool display_ready();
void display_set_temperature(float temperature_c);
void display_sleep();

// Writes the framebuffer and runs a full refresh. Returns true when the panel
// finished the refresh.
bool display_paint_panel();

// Refreshes one rectangle from the persistent framebuffer. On the E1003 the
// driver aligns X to 32-pixel boundaries in controller coordinates (accounting
// for the mirrored X axis and the 1872-pixel panel edge), then maps the box
// back to the framebuffer. Supports GC16 (default selection) and explicit DU;
// the Sticky driver only supports full refreshes and returns false.
bool display_paint_rect(int x, int y, int w, int h, DisplayRefreshMode mode = DisplayRefreshMode::Auto);

// Decodes a QOI page in page orientation into the framebuffer with
// rotation = (compiled rotation + server rotation) % 360. Returns DoesNotFit
// for dimensions that do not match the rotated display and NotQoi for a stream
// that is not a complete QOI image. The panel is not touched on failure.
DecodeResult display_decode_qoi(const uint8_t *data, size_t len, int total_rotation);

// Rotates a raw 2bpp gray4 page frame (page orientation) into the framebuffer.
// Sticky only; the E1003 has no raw gray4 path yet.
DecodeResult display_decode_raw(const uint8_t *data, size_t len, int total_rotation);

// Diagnostic/setup screen and OTA update screen, drawn in the compiled
// orientation with the 5x7 font. Clears the shown hash on success.
bool display_show_text(const std::string &text);

// Bring-up selftest: Sticky color bars/ramp; E1003 16-level ramp and
// partial-update pass.
bool display_run_selftest();

uint8_t *display_panel_buffer();
