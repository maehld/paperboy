// Host check for the firmware failed-sync sleep backoff (ADR 0251).
// Build and run from the repository root:
//   cc -x c -std=c11 -Ifirmware/idf/src/core firmware/idf/src/core/retry_policy.cpp firmware/idf/test/test_retry_policy.c -o /tmp/test_retry_policy && /tmp/test_retry_policy
#include "retry_policy.h"

#include <stdio.h>

static int expect(const char *what, uint32_t got, uint32_t want) {
  if (got != want) {
    printf("%s: FAIL (got %u, want %u)\n", what, got, want);
    return 0;
  }
  return 1;
}

int main(void) {
  int ok = 1;
  ok &= expect("no failure uses the minimum", pb_failed_sync_sleep_s(0), 60);
  ok &= expect("first failure uses the minimum", pb_failed_sync_sleep_s(1), 60);
  ok &= expect("second failure doubles", pb_failed_sync_sleep_s(2), 120);
  ok &= expect("third failure doubles", pb_failed_sync_sleep_s(3), 240);
  ok &= expect("fourth failure doubles", pb_failed_sync_sleep_s(4), 480);
  ok &= expect("fifth failure caps at maximum", pb_failed_sync_sleep_s(5), 900);
  ok &= expect("many failures stay capped", pb_failed_sync_sleep_s(255), 900);
  printf("retry policy: %s\n", ok ? "ok" : "FAIL");
  return ok ? 0 : 1;
}
