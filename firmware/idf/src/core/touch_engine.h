// Shared GT911 tap and swipe state machine for boards with a touch controller.
// Board code supplies points in the compiled orientation; the engine applies
// the server rotation into page coordinates and queues touch/swipe events
// (ADR 0226, ADR 0227).
#pragma once

#include <cstdint>

// A point from the controller while the contact is down or begins.
void touch_engine_point(uint16_t display_x, uint16_t display_y);

// The controller reports no point: finishes the contact and returns true when
// a tap or swipe event was queued.
bool touch_engine_release();

// Drops the current contact without an event (disabled input or read error).
void touch_engine_cancel();

// Cancels a contact that has not reported for the stale timeout.
void touch_engine_tick();
