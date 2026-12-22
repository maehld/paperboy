// Host check for the bounded OTA confirmation state (ADR 0248).
// Build and run from the repository root:
//   cc -x c -std=c11 -Ifirmware/idf/src/core firmware/idf/src/core/ota_confirm.cpp firmware/idf/test/test_ota_confirm.c -o /tmp/test_ota_confirm && /tmp/test_ota_confirm
#include "ota_confirm.h"

#include <stdio.h>

static int expect(const char *what, int got, int want) {
  if (got != want) {
    printf("%s: FAIL (got %d, want %d)\n", what, got, want);
    return 0;
  }
  return 1;
}

int main(void) {
  int ok = 1;

  // A successful first sync confirms the pending image.
  PbOtaConfirmState state = {false, 0};
  expect("no pending before begin", pb_ota_confirm_pending(&state), 0);
  ok &= expect("already confirmed allows sleep", pb_ota_confirm_unconfirmed(&state), 1);
  pb_ota_confirm_begin(&state);
  ok &= expect("pending after begin", pb_ota_confirm_pending(&state), 1);
  ok &= expect("sync confirms pending", pb_ota_confirm_sync(&state), 1);
  ok &= expect("confirmed after sync", pb_ota_confirm_pending(&state), 0);
  ok &= expect("second sync does not confirm again", pb_ota_confirm_sync(&state), 0);

  // A Wi-Fi outage confirms after the bounded number of unconfirmed starts.
  PbOtaConfirmState outage = {false, 0};
  pb_ota_confirm_begin(&outage);
  for (unsigned i = 1; i < PB_OTA_UNCONFIRMED_LIMIT; i++) {
    ok &= expect("retry during outage", pb_ota_confirm_unconfirmed(&outage), 0);
    ok &= expect("still pending", pb_ota_confirm_pending(&outage), 1);
  }
  ok &= expect("limit confirms", pb_ota_confirm_unconfirmed(&outage), 1);
  ok &= expect("not pending after limit", pb_ota_confirm_pending(&outage), 0);
  ok &= expect("sleep after confirmation", pb_ota_confirm_unconfirmed(&outage), 1);

  printf("ota confirm: %s\n", ok ? "ok" : "FAIL");
  return ok ? 0 : 1;
}
