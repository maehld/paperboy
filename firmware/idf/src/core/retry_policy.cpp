// Sleep backoff after failed syncs (ADR 0251).
#include "retry_policy.h"

uint32_t pb_failed_sync_sleep_s(uint8_t failures) {
  uint32_t seconds = PB_FAILED_SYNC_MIN_S;
  for (uint8_t i = 1; i < failures; i++) {
    if (seconds >= PB_FAILED_SYNC_MAX_S / 2U) {
      return PB_FAILED_SYNC_MAX_S;
    }
    seconds *= 2U;
  }
  return seconds > PB_FAILED_SYNC_MAX_S ? PB_FAILED_SYNC_MAX_S : seconds;
}
