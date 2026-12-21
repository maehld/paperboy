// GT911 touch on I2C0 through the vendored Seeed component. The transform
// matches firmware/esphome/sticky.yaml (swap_xy, mirror_x, mirror_y -> the
// compiled orientation), followed by paperboy.h's rotation into page
// coordinates. One tap or swipe event is queued at release (ADR 0227).
#pragma once

bool touch_supported();
void touch_init();
void touch_set_enabled(bool enabled);
bool touch_poll();  // true when a tap or swipe event was queued

// Prepares the digitiser for deep sleep. Returns true when touch wake is armed
// for this sleep and the board must keep the controller powered and INT in the
// EXT1 mask.
bool touch_prepare_deep_sleep();
