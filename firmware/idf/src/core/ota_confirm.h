// Bounded confirmation state of a newly installed image (ADR 0248, amending
// ADR 0232). Kept C-compatible so the host check runs the same code.
#pragma once

#include <stdbool.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

// Maximum unconfirmed starts before the firmware confirms an image without a
// sync, so a Wi-Fi outage does not roll the update back.
#define PB_OTA_UNCONFIRMED_LIMIT 3U

typedef struct {
  bool awaiting;
  uint32_t unconfirmed;
} PbOtaConfirmState;

// Starts the trial of a newly booted image.
void pb_ota_confirm_begin(PbOtaConfirmState *state);

bool pb_ota_confirm_pending(const PbOtaConfirmState *state);

// Marks a successful sync. Returns true when the image must be confirmed.
bool pb_ota_confirm_sync(PbOtaConfirmState *state);

// Counts one start or sleep attempt without a sync. Returns true when the
// image must be confirmed to avoid a rollback caused by an outage.
bool pb_ota_confirm_unconfirmed(PbOtaConfirmState *state);

#ifdef __cplusplus
}
#endif
