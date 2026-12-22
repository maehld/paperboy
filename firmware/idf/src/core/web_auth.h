// Device web UI CSRF token, admin code and Basic authentication helpers
// (ADR 0254). Kept C-compatible so the host test runs the same code.
#pragma once

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

enum {
  PB_WEB_CSRF_BYTES = 16,
  PB_WEB_CSRF_TOKEN_LEN = PB_WEB_CSRF_BYTES * 2,
  PB_WEB_ADMIN_CODE_LEN = 8,
};

void pb_web_csrf_token_format(const uint8_t bytes[PB_WEB_CSRF_BYTES],
                              char out[PB_WEB_CSRF_TOKEN_LEN + 1]);
bool pb_web_csrf_token_matches(const char *expected, const char *given);
void pb_web_admin_code_format(const uint8_t bytes[PB_WEB_ADMIN_CODE_LEN],
                              char out[PB_WEB_ADMIN_CODE_LEN + 1]);
bool pb_web_admin_code_matches(const char *expected, const char *given);
bool pb_web_basic_password(const char *header, char *out, size_t cap);
bool pb_web_url_changed(const char *old_url, const char *new_url);

#ifdef __cplusplus
}
#endif
