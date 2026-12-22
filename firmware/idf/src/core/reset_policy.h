// Reset classification and crash-loop protection for the own firmware.
// Kept C-compatible so the host test runs the same rules (ADR 0250).
#pragma once

#include <stdbool.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

enum PbResetKind {
  PB_RESET_POWER_ON = 0,
  PB_RESET_DEEP_SLEEP,
  PB_RESET_CLEAN,
  PB_RESET_CRASH,
  PB_RESET_OTHER,
};

// The number of consecutive crash resets before the firmware sleeps instead
// of starting another cycle.
#define PB_CRASH_LOOP_LIMIT 3

// Only a normal power-on shows the splash and keeps the web UI awake.
bool pb_reset_allows_long_awake(enum PbResetKind kind);

// A normal power-on or an intentional restart clears the crash counter.
bool pb_reset_clears_crash_count(enum PbResetKind kind);

// Returns the next stored crash count, capped at PB_CRASH_LOOP_LIMIT.
uint8_t pb_crash_count_after_boot(uint8_t previous, enum PbResetKind kind);

// True when a crash boot reached the limit and must sleep first.
bool pb_crash_loop_sleeps(uint8_t count, enum PbResetKind kind);

#ifdef __cplusplus
}
#endif
