// Host check for the full-length Wi-Fi credential copy (issue #860).
// Build and run from the repository root:
//   cc -x c -std=c11 -Ifirmware/idf/src/core firmware/idf/src/core/wifi_credentials.cpp firmware/idf/test/test_wifi_credentials.c -o /tmp/test_wifi_credentials && /tmp/test_wifi_credentials
#include "wifi_credentials.h"

#include <stdio.h>
#include <string.h>

static int expect(const char *what, int got, int want) {
  if (got != want) {
    printf("%s: FAIL (got %d, want %d)\n", what, got, want);
    return 0;
  }
  return 1;
}

static void fill_bytes(char *dst, size_t len, char byte) {
  for (size_t i = 0; i < len; i++) {
    dst[i] = byte;
  }
}

int main(void) {
  int ok = 1;

  // Maximum lengths: all 32 SSID bytes and all 64 password characters survive.
  char ssid32[PB_WIFI_SSID_MAX];
  char pass64[PB_WIFI_PASSWORD_MAX];
  char ssid_full[PB_WIFI_SSID_MAX];
  char pass_full[PB_WIFI_PASSWORD_MAX];
  fill_bytes(ssid_full, sizeof(ssid_full), 'S');
  fill_bytes(pass_full, sizeof(pass_full), 'P');
  ok &= expect("32-byte SSID accepted",
               pb_wifi_copy_credentials(ssid32, sizeof(ssid32), ssid_full, sizeof(ssid_full),
                                        pass64, sizeof(pass64), pass_full, sizeof(pass_full)),
               1);
  ok &= expect("32-byte SSID copied", memcmp(ssid32, ssid_full, sizeof(ssid32)), 0);
  ok &= expect("64-char password copied", memcmp(pass64, pass_full, sizeof(pass64)), 0);

  // Shorter values end with a NUL and zero-fill the rest of the field.
  char ssid_short[PB_WIFI_SSID_MAX];
  char pass_short[PB_WIFI_PASSWORD_MAX];
  memset(ssid_short, 'x', sizeof(ssid_short));
  memset(pass_short, 'x', sizeof(pass_short));
  ok &= expect("short credentials accepted",
               pb_wifi_copy_credentials(ssid_short, sizeof(ssid_short), "home", 4, pass_short,
                                        sizeof(pass_short), "secret", 6),
               1);
  ok &= expect("short SSID NUL", ssid_short[4] == '\0', 1);
  ok &= expect("short SSID zero fill", ssid_short[31] == '\0', 1);
  ok &= expect("short password NUL", pass_short[6] == '\0', 1);
  ok &= expect("short password zero fill", pass_short[63] == '\0', 1);

  // One byte too long is rejected and leaves both fields unchanged.
  char ssid_bad[PB_WIFI_SSID_MAX];
  char pass_bad[PB_WIFI_PASSWORD_MAX];
  char ssid33[PB_WIFI_SSID_MAX + 1];
  char pass65[PB_WIFI_PASSWORD_MAX + 1];
  fill_bytes(ssid_bad, sizeof(ssid_bad), 'x');
  fill_bytes(pass_bad, sizeof(pass_bad), 'y');
  fill_bytes(ssid33, sizeof(ssid33), 'S');
  fill_bytes(pass65, sizeof(pass65), 'P');
  ok &= expect("33-byte SSID rejected",
               pb_wifi_copy_credentials(ssid_bad, sizeof(ssid_bad), ssid33, sizeof(ssid33), pass_bad,
                                        sizeof(pass_bad), pass_full, sizeof(pass_full)),
               0);
  ok &= expect("rejected leaves SSID", ssid_bad[0] == 'x', 1);
  ok &= expect("65-char password rejected",
               pb_wifi_copy_credentials(ssid_bad, sizeof(ssid_bad), ssid_full, sizeof(ssid_full),
                                        pass_bad, sizeof(pass_bad), pass65, sizeof(pass65)),
               0);
  ok &= expect("rejected leaves password", pass_bad[0] == 'y', 1);

  // An open network has an empty password.
  char pass_empty[PB_WIFI_PASSWORD_MAX];
  fill_bytes(pass_empty, sizeof(pass_empty), 'x');
  ok &= expect("empty password accepted",
               pb_wifi_copy_credentials(ssid_short, sizeof(ssid_short), "open", 4, pass_empty,
                                        sizeof(pass_empty), "", 0),
               1);
  ok &= expect("empty password zero fill", pass_empty[0] == '\0', 1);

  printf("wifi credentials: %s\n", ok ? "ok" : "FAIL");
  return ok ? 0 : 1;
}
