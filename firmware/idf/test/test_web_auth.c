// Host check for the device web UI auth helpers (ADR 0254).
// Build and run from the repository root:
//   cc -x c -std=c11 -Ifirmware/idf/src/core firmware/idf/src/core/web_auth.cpp firmware/idf/test/test_web_auth.c -o /tmp/test_web_auth && /tmp/test_web_auth
#include "web_auth.h"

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
  uint8_t bytes[PB_WEB_CSRF_BYTES];
  for (size_t i = 0; i < sizeof(bytes); i++) {
    bytes[i] = (uint8_t)(0xA0U + i * 0x11U);
  }
  char token[PB_WEB_CSRF_TOKEN_LEN + 1] = {};
  pb_web_csrf_token_format(bytes, token);
  ok &= expect("token length", strlen(token) == PB_WEB_CSRF_TOKEN_LEN, 1);
  ok &= expect("token format", strcmp(token, "a0b1c2d3e4f5061728394a5b6c7d8e9f") == 0, 1);
  ok &= expect("same token", pb_web_csrf_token_matches(token, token), 1);
  char wrong[PB_WEB_CSRF_TOKEN_LEN + 1];
  memcpy(wrong, token, sizeof(wrong));
  wrong[PB_WEB_CSRF_TOKEN_LEN - 1] = wrong[PB_WEB_CSRF_TOKEN_LEN - 1] == 'f' ? 'e' : 'f';
  ok &= expect("wrong token", pb_web_csrf_token_matches(token, wrong), 0);
  ok &= expect("short token", pb_web_csrf_token_matches(token, "a0b1"), 0);
  char longer[PB_WEB_CSRF_TOKEN_LEN + 2];
  memcpy(longer, token, sizeof(token));
  longer[PB_WEB_CSRF_TOKEN_LEN] = '0';
  longer[PB_WEB_CSRF_TOKEN_LEN + 1] = 0;
  ok &= expect("long token", pb_web_csrf_token_matches(token, longer), 0);
  ok &= expect("empty expected", pb_web_csrf_token_matches("", ""), 0);
  ok &= expect("null given", pb_web_csrf_token_matches(token, NULL), 0);
  ok &= expect("null expected", pb_web_csrf_token_matches(NULL, token), 0);

  uint8_t admin_bytes[PB_WEB_ADMIN_CODE_LEN] = {0, 1, 2, 3, 4, 5, 6, 7};
  char admin[PB_WEB_ADMIN_CODE_LEN + 1] = {};
  pb_web_admin_code_format(admin_bytes, admin);
  ok &= expect("admin code", strcmp(admin, "ABCDEFGH") == 0, 1);
  uint8_t high_bits[PB_WEB_ADMIN_CODE_LEN];
  memset(high_bits, 0xFF, sizeof(high_bits));
  char admin_high[PB_WEB_ADMIN_CODE_LEN + 1] = {};
  pb_web_admin_code_format(high_bits, admin_high);
  ok &= expect("admin alphabet", strcmp(admin_high, "99999999") == 0, 1);
  ok &= expect("same admin code", pb_web_admin_code_matches(admin, admin), 1);
  ok &= expect("lowercase admin code", pb_web_admin_code_matches(admin, "abcdefgh"), 1);
  ok &= expect("wrong admin code", pb_web_admin_code_matches(admin, "ABCDEFGI"), 0);
  ok &= expect("short admin code", pb_web_admin_code_matches(admin, "ABCDEFG"), 0);
  ok &= expect("empty admin code", pb_web_admin_code_matches("", ""), 0);
  ok &= expect("null admin code", pb_web_admin_code_matches(admin, NULL), 0);

  char password[128] = {};
  ok &= expect("basic password",
               pb_web_basic_password("Basic dXNlcjpwYXNz", password, sizeof(password)), 1);
  ok &= expect("basic password value", strcmp(password, "pass") == 0, 1);
  ok &= expect("basic empty user",
               pb_web_basic_password("Basic OnBhc3M=", password, sizeof(password)), 1);
  ok &= expect("basic empty user value", strcmp(password, "pass") == 0, 1);
  ok &= expect("basic admin code",
               pb_web_basic_password("Basic dXNlcjpBQkNERUZHSA==", password, sizeof(password)), 1);
  ok &= expect("basic admin code value", strcmp(password, "ABCDEFGH") == 0, 1);
  ok &= expect("basic scheme case",
               pb_web_basic_password("basic dXNlcjpwYXNz", password, sizeof(password)), 1);
  ok &= expect("bearer refused", pb_web_basic_password("Bearer dXNlcjpwYXNz", password, sizeof(password)), 0);
  ok &= expect("missing colon refused",
               pb_web_basic_password("Basic dXNlcg==", password, sizeof(password)), 0);
  ok &= expect("bad base64 refused",
               pb_web_basic_password("Basic dXNlcjpwYXN!", password, sizeof(password)), 0);
  ok &= expect("missing padding refused",
               pb_web_basic_password("Basic dXNlcjpwYXN", password, sizeof(password)), 0);
  ok &= expect("small output refused",
               pb_web_basic_password("Basic dXNlcjpwYXNz", password, 3), 0);
  ok &= expect("empty password refused",
               pb_web_basic_password("Basic dXNlcjo=", password, sizeof(password)), 0);
  ok &= expect("null header refused", pb_web_basic_password(NULL, password, sizeof(password)), 0);
  ok &= expect("short header refused", pb_web_basic_password("Basic", password, sizeof(password)), 0);

  ok &= expect("same url", pb_web_url_changed("http://10.1.1.2:8090", "http://10.1.1.2:8090"), 0);
  ok &= expect("changed host", pb_web_url_changed("http://10.1.1.2:8090", "http://10.1.1.3:8090"), 1);
  ok &= expect("changed path", pb_web_url_changed("http://10.1.1.2:8090", "http://10.1.1.2:8090/pb"), 1);
  ok &= expect("changed scheme", pb_web_url_changed("http://10.1.1.2", "https://10.1.1.2"), 1);
  ok &= expect("empty urls", pb_web_url_changed("", ""), 0);
  ok &= expect("null old url", pb_web_url_changed(NULL, ""), 0);
  ok &= expect("new url from empty", pb_web_url_changed(NULL, "http://10.1.1.2"), 1);
  printf("web auth: %s\n", ok ? "ok" : "FAIL");
  return ok ? 0 : 1;
}
