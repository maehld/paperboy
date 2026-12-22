// Host check for the bounded button-wake wait before deep sleep (issue #859).
// Build and run from the repository root:
//   cc -x c -std=c11 -Ifirmware/idf/src/core firmware/idf/src/core/sleep_wake.cpp firmware/idf/test/test_sleep_wake.c -o /tmp/test_sleep_wake && /tmp/test_sleep_wake
#include "sleep_wake.h"

#include <stdio.h>
#include <string.h>

typedef struct {
  uint32_t now_ms;
  uint32_t delays;
  uint32_t release_ms[64];
} Sim;

static bool pin_high(void *ctx, uint8_t pin) {
  const Sim *sim = (const Sim *) ctx;
  return sim->now_ms >= sim->release_ms[pin];
}

static void delay_ms(void *ctx, uint32_t ms) {
  Sim *sim = (Sim *) ctx;
  sim->now_ms += ms;
  sim->delays++;
}

static int expect(const char *what, int got, int want) {
  if (got != want) {
    printf("%s: FAIL (got %d, want %d)\n", what, got, want);
    return 0;
  }
  return 1;
}

int main(void) {
  int ok = 1;
  const uint8_t pins[] = {4, 5, 6};

  // A stuck pin is left out of the EXT1 mask after the bounded wait.
  Sim stuck;
  memset(&stuck, 0, sizeof(stuck));
  stuck.release_ms[5] = 1000000;
  uint64_t dropped = 0;
  uint64_t mask = pb_sleep_wait_released(pins, 3, PB_SLEEP_WAKE_RELEASE_MS, pin_high, delay_ms, &stuck,
                                         &dropped);
  ok &= expect("stuck mask", mask == ((1ULL << 4) | (1ULL << 6)), 1);
  ok &= expect("stuck dropped", dropped == (1ULL << 5), 1);
  ok &= expect("stuck waited the limit", stuck.now_ms == PB_SLEEP_WAKE_RELEASE_MS, 1);

  // A pin that releases during the wait stays in the mask.
  Sim release;
  memset(&release, 0, sizeof(release));
  release.release_ms[5] = 100;
  dropped = 0;
  mask = pb_sleep_wait_released(pins, 3, PB_SLEEP_WAKE_RELEASE_MS, pin_high, delay_ms, &release, &dropped);
  ok &= expect("released mask", mask == ((1ULL << 4) | (1ULL << 5) | (1ULL << 6)), 1);
  ok &= expect("released dropped", dropped == 0, 1);
  ok &= expect("released waited", release.now_ms == 100, 1);

  // A zero timeout drops a low pin at once without a delay call.
  Sim instant;
  memset(&instant, 0, sizeof(instant));
  instant.release_ms[5] = 1000000;
  dropped = 0;
  mask = pb_sleep_wait_released(pins, 3, 0, pin_high, delay_ms, &instant, &dropped);
  ok &= expect("instant mask", mask == ((1ULL << 4) | (1ULL << 6)), 1);
  ok &= expect("instant dropped", dropped == (1ULL << 5), 1);
  ok &= expect("instant no delay", instant.delays == 0, 1);

  printf("sleep wake: %s\n", ok ? "ok" : "FAIL");
  return ok ? 0 : 1;
}
