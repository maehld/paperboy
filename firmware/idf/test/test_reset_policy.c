// Host check for the firmware reset and crash-loop rules (ADR 0250).
// Build and run from the repository root:
//   cc -x c -std=c11 -Ifirmware/idf/src/core firmware/idf/src/core/reset_policy.cpp firmware/idf/test/test_reset_policy.c -o /tmp/test_reset_policy && /tmp/test_reset_policy
#include "reset_policy.h"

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
  ok &= expect("power-on allows long awake", pb_reset_allows_long_awake(PB_RESET_POWER_ON), 1);
  ok &= expect("deep sleep does not allow long awake", pb_reset_allows_long_awake(PB_RESET_DEEP_SLEEP), 0);
  ok &= expect("software reset does not allow long awake", pb_reset_allows_long_awake(PB_RESET_CLEAN), 0);
  ok &= expect("crash does not allow long awake", pb_reset_allows_long_awake(PB_RESET_CRASH), 0);
  ok &= expect("other reset does not allow long awake", pb_reset_allows_long_awake(PB_RESET_OTHER), 0);

  ok &= expect("power-on clears crash count", pb_crash_count_after_boot(2, PB_RESET_POWER_ON), 0);
  ok &= expect("software reset clears crash count", pb_crash_count_after_boot(2, PB_RESET_CLEAN), 0);
  ok &= expect("deep sleep keeps crash count", pb_crash_count_after_boot(2, PB_RESET_DEEP_SLEEP), 2);
  ok &= expect("crash increments crash count", pb_crash_count_after_boot(0, PB_RESET_CRASH), 1);
  ok &= expect("crash counts to limit", pb_crash_count_after_boot(2, PB_RESET_CRASH), 3);
  ok &= expect("crash count stays capped", pb_crash_count_after_boot(3, PB_RESET_CRASH), 3);
  ok &= expect("stored count is clamped", pb_crash_count_after_boot(9, PB_RESET_DEEP_SLEEP), 3);

  ok &= expect("crash below limit starts a cycle", pb_crash_loop_sleeps(2, PB_RESET_CRASH), 0);
  ok &= expect("crash at limit sleeps", pb_crash_loop_sleeps(3, PB_RESET_CRASH), 1);
  ok &= expect("deep sleep wake retries after fallback", pb_crash_loop_sleeps(3, PB_RESET_DEEP_SLEEP), 0);
  ok &= expect("software reset retries", pb_crash_loop_sleeps(3, PB_RESET_CLEAN), 0);
  printf("reset policy: %s\n", ok ? "ok" : "FAIL");
  return ok ? 0 : 1;
}
