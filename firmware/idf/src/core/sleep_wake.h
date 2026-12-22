// Bounded release wait for button wake pins before deep sleep. Kept
// C-compatible so the host check runs the same code.
#pragma once

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

// A button held this long is left out of the EXT1 wake mask.
#define PB_SLEEP_WAKE_RELEASE_MS 3000U

typedef bool (*PbSleepPinHighFn)(void *ctx, uint8_t pin);
typedef void (*PbSleepDelayFn)(void *ctx, uint32_t ms);

// Waits at most timeout_ms for every listed pin to read high. The returned
// word is the EXT1 GPIO mask of the pins that are high. Pins still low at the
// timeout are left out and reported in dropped_mask when it is not null.
uint64_t pb_sleep_wait_released(const uint8_t *pins, size_t count, uint32_t timeout_ms,
                                PbSleepPinHighFn pin_high, PbSleepDelayFn delay, void *ctx,
                                uint64_t *dropped_mask);

#ifdef __cplusplus
}
#endif
