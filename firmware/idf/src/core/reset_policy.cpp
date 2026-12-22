// Reset classification and bounded crash-loop rules (ADR 0250).
#include "reset_policy.h"

bool pb_reset_allows_long_awake(enum PbResetKind kind) { return kind == PB_RESET_POWER_ON; }

bool pb_reset_clears_crash_count(enum PbResetKind kind) {
  return kind == PB_RESET_POWER_ON || kind == PB_RESET_CLEAN;
}

uint8_t pb_crash_count_after_boot(uint8_t previous, enum PbResetKind kind) {
  if (previous > PB_CRASH_LOOP_LIMIT) {
    previous = PB_CRASH_LOOP_LIMIT;
  }
  if (pb_reset_clears_crash_count(kind)) {
    return 0;
  }
  if (kind != PB_RESET_CRASH) {
    return previous;
  }
  if (previous < PB_CRASH_LOOP_LIMIT) {
    return (uint8_t)(previous + 1);
  }
  return PB_CRASH_LOOP_LIMIT;
}

bool pb_crash_loop_sleeps(uint8_t count, enum PbResetKind kind) {
  return kind == PB_RESET_CRASH && count >= PB_CRASH_LOOP_LIMIT;
}
