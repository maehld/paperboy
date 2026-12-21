// Panel backend selected at compile time by the board layer.
#pragma once

#include <cstddef>
#include <cstdint>

enum class PanelLutMode : uint8_t {
  Register = 0,
  Otp = 1,
};

struct PanelSettings {
  bool invert_colors = false;
  PanelLutMode gray4_lut_mode = PanelLutMode::Register;
  PanelLutMode mono_lut_mode = PanelLutMode::Register;
};

bool panel_init();
void panel_set_temperature(float temperature_c);
void panel_sleep();

// Panel settings exist only on panels whose batch properties are configurable
// at runtime (the E1001). Other boards return false.
bool panel_has_settings();
PanelSettings panel_default_settings();
bool panel_apply_settings(const PanelSettings &settings);

// Sticky and E1001: writes the full 2 bpp gray4 frame and drives the refresh.
bool panel_paint_gray4(const uint8_t *fb);

// Sticky and E1001: writes the full 1 bpp mono overlay buffer and drives a full refresh.
bool panel_paint_mono_full(const uint8_t *fb);

// Sticky and E1001: drives one partial mono refresh of an 8-pixel aligned crop.
bool panel_paint_mono_partial(const uint8_t *crop, int row_bytes, int x, int y, int width, int height);

// E1003: writes the full 4 bpp gray16 frame and drives a full GC16 refresh.
bool panel_paint_gray16(const uint8_t *fb);

// E1003: drives one GC16 partial refresh of a rectangle from the persistent
// 4 bpp gray16 framebuffer (ADR 0229). The driver aligns X to 32-pixel
// controller boundaries.
bool panel_paint_gray16_rect(const uint8_t *fb, int x, int y, int w, int h);

// E1003 selftest only: explicit fast two-level DU refresh of a binary
// rectangle. The overlay path stays on GC16 because reduced grayscale and DU
// ghost on these panels.
bool panel_paint_gray16_rect_du(const uint8_t *fb, int x, int y, int w, int h);
