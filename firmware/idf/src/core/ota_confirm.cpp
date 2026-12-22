#include "ota_confirm.h"

void pb_ota_confirm_begin(PbOtaConfirmState *state) {
  state->awaiting = true;
  state->unconfirmed = 0;
}

bool pb_ota_confirm_pending(const PbOtaConfirmState *state) { return state->awaiting; }

bool pb_ota_confirm_sync(PbOtaConfirmState *state) {
  if (!state->awaiting) {
    return false;
  }
  state->awaiting = false;
  state->unconfirmed = 0;
  return true;
}

bool pb_ota_confirm_unconfirmed(PbOtaConfirmState *state) {
  if (!state->awaiting) {
    return true;
  }
  state->unconfirmed++;
  if (state->unconfirmed < PB_OTA_UNCONFIRMED_LIMIT) {
    return false;
  }
  state->awaiting = false;
  state->unconfirmed = 0;
  return true;
}
