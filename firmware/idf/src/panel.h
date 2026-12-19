// Panel backend selected at compile time by board.h.
#pragma once

#include <cstdint>

#include "display.h"

bool panel_init();
void panel_set_temperature(float temperature_c);
void panel_sleep();
bool panel_paint_full(const uint8_t *fb);
bool panel_paint_rect(const uint8_t *fb, int x, int y, int w, int h, DisplayRefreshMode mode);
