// Panel backend selected at compile time by the board layer.
#pragma once

#include <cstddef>
#include <cstdint>

bool panel_init();
void panel_set_temperature(float temperature_c);
void panel_sleep();

// Writes the full 2 bpp gray4 frame and drives the gray4 refresh.
bool panel_paint_gray4(const uint8_t *fb);

// Writes the full 1 bpp mono overlay buffer and drives a full refresh.
bool panel_paint_mono_full(const uint8_t *fb);

// Drives one partial mono refresh of an 8-pixel aligned crop.
bool panel_paint_mono_partial(const uint8_t *crop, int row_bytes, int x, int y, int width, int height);
