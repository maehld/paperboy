// Sleep backoff after failed syncs for the own firmware (ADR 0251).
// Kept C-compatible so the host test runs the same rules.
#pragma once

#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

#define PB_FAILED_SYNC_MIN_S 60U
#define PB_FAILED_SYNC_MAX_S 900U

// One failed wake sleeps for the minimum. Each further failure doubles the
// sleep up to the maximum.
uint32_t pb_failed_sync_sleep_s(uint8_t failures);

#ifdef __cplusplus
}
#endif
