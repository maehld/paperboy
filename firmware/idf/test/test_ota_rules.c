// Host check for the firmware manifest field rules (ADR 0234).
// Build and run from the repository root:
//   cc -x c -std=c11 -Ifirmware/idf/src/core firmware/idf/src/core/ota_rules.cpp firmware/idf/test/test_ota_rules.c -o /tmp/test_ota_rules && /tmp/test_ota_rules
#include "ota_rules.h"

#include <stdio.h>
#include <string.h>

static int expect(const char *what, int got, int want) {
  if (got != want) {
    printf("%s: FAIL (got %d, want %d)\n", what, got, want);
    return 0;
  }
  return 1;
}

int main(void) {
  int ok = 1;
  struct {
    const char *text;
    int valid;
  } names[] = {
      {"sticky", 1},
      {"e-paper-2", 1},
      {"a", 1},
      {"Sticky", 0},
      {"sticky_1", 0},
      {"", 0},
      {"0123456789012345678901234567890123456789", 1},
      {"01234567890123456789012345678901234567890", 0},
  };
  for (size_t i = 0; i < sizeof(names) / sizeof(names[0]); i++) {
    char label[96];
    snprintf(label, sizeof(label), "name %s", names[i].text);
    ok &= expect(label, pb_ota_valid_name(names[i].text, strlen(names[i].text)), names[i].valid);
  }
  struct {
    const char *text;
    int valid;
  } versions[] = {
      {"0.3.0", 1},
      {"1", 1},
      {"1.4.0-rc.1", 1},
      {"1.4.0-idf-rc.1", 1},
      {"1.4.0-rc-1", 1},
      {"1.4.0-20261112", 1},
      {"1.4.0--", 1},
      {"", 0},
      {"v0.3.0", 0},
      {"1.4.0-", 0},
      {"1.4.0-rc..1", 0},
      {".1", 0},
      {"1.", 0},
      {"1..2", 0},
      {"1.4.x", 0},
      {"1.4.0-rc 1", 0},
      {"1.4.0-rc_1", 0},
      {"1234567890.1", 0},
      {"1.0.0-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 0},
      {"1.0.0-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 1},
  };
  for (size_t i = 0; i < sizeof(versions) / sizeof(versions[0]); i++) {
    char label[96];
    snprintf(label, sizeof(label), "version %s", versions[i].text);
    ok &= expect(label, pb_ota_valid_version(versions[i].text, strlen(versions[i].text)), versions[i].valid);
  }
  printf("ota rules: %s\n", ok ? "ok" : "FAIL");
  return ok ? 0 : 1;
}
