// Shared image-display layer: QOI decode, rotation, mono overlay patches, text
// screens and selftest. The hardware panel backend lives in boards/<board>/.
#pragma once

#include <cstddef>
#include <cstdint>
#include <string>

enum class DecodeResult {
  Ok = 0,
  NotQoi,
  DoesNotFit,
};

bool display_init();
bool display_ready();
void display_set_temperature(float temperature_c);
void display_sleep();

// Writes the 96 KiB gray4 panel buffer and drives the gray4 refresh. Returns
// true when the panel finished the refresh.
bool display_paint_panel();

// Decodes a QOI page in page orientation into the panel buffer with
// rotation = (compiled board rotation + server rotation) % 360. Returns
// DoesNotFit for dimensions that do not match the rotated display and NotQoi
// for a stream that is not a complete QOI image. The panel is not touched on
// failure.
DecodeResult display_decode_qoi(const uint8_t *data, size_t len, int total_rotation);

// Decodes a QOI overlay in page orientation into the mono buffer with the
// ordered dither and the same rotation. The panel is not touched on failure.
DecodeResult display_decode_qoi_mono(const uint8_t *data, size_t len, int total_rotation);

// Decodes a QOI overlay patch into the mono buffer at x/y without clearing the
// rest. Validates the patch bounds and QOI dimensions against the rotated page.
DecodeResult display_decode_qoi_mono_patch(const uint8_t *data, size_t len, int total_rotation, int x, int y,
                                           int width, int height);

// Drives a full mono refresh of the mono buffer from the panel top-left. Resets
// the partial hygiene counter on success.
bool display_paint_mono_full();

// Drives one partial mono refresh over the union of decoded patches. Before a
// baseline full refresh or after BOARD_MONO_PARTIAL_LIMIT partials it performs
// a full mono refresh instead.
bool display_paint_mono_partial();

// Status screens of the own firmware, drawn in the compiled orientation with
// the lockup of docs/logo and the faces of ADR 0098. Each clears the shown hash
// on success.
bool display_show_splash();
bool display_show_setup(const std::string &text);
bool display_show_update(const std::string &version);

// Bring-up selftest: color bars, then a four-level ramp/ghost pattern.
bool display_run_selftest();

uint8_t *display_panel_buffer();
