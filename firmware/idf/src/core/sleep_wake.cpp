#include "sleep_wake.h"

uint64_t pb_sleep_wait_released(const uint8_t *pins, size_t count, uint32_t timeout_ms,
                                PbSleepPinHighFn pin_high, PbSleepDelayFn delay, void *ctx,
                                uint64_t *dropped_mask) {
  uint64_t mask = 0;
  uint64_t dropped = 0;
  uint32_t elapsed = 0;
  const uint32_t step_ms = 20;
  for (;;) {
    mask = 0;
    dropped = 0;
    for (size_t i = 0; i < count; i++) {
      const uint8_t pin = pins[i];
      if (pin_high(ctx, pin)) {
        mask |= 1ULL << pin;
      } else {
        dropped |= 1ULL << pin;
      }
    }
    if (dropped == 0 || elapsed >= timeout_ms) {
      break;
    }
    uint32_t wait = timeout_ms - elapsed;
    if (wait > step_ms) {
      wait = step_ms;
    }
    delay(ctx, wait);
    elapsed += wait;
  }
  if (dropped_mask != NULL) {
    *dropped_mask = dropped;
  }
  return mask;
}
