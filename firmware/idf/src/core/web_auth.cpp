// Device web UI CSRF token, admin code and Basic authentication helpers
// (ADR 0254). Kept C-compatible so the host test runs the same code.
#include "web_auth.h"

#include <string.h>

static const char ADMIN_ALPHABET[] = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789";

static char lower_hex(unsigned value) {
  return (char)(value < 10 ? '0' + value : 'a' + value - 10);
}

static char upper_ascii(char c) {
  return (c >= 'a' && c <= 'z') ? (char)(c - 'a' + 'A') : c;
}

void pb_web_csrf_token_format(const uint8_t bytes[PB_WEB_CSRF_BYTES],
                              char out[PB_WEB_CSRF_TOKEN_LEN + 1]) {
  for (size_t i = 0; i < PB_WEB_CSRF_BYTES; i++) {
    out[i * 2] = lower_hex(bytes[i] >> 4);
    out[i * 2 + 1] = lower_hex(bytes[i] & 0x0FU);
  }
  out[PB_WEB_CSRF_TOKEN_LEN] = 0;
}

bool pb_web_csrf_token_matches(const char *expected, const char *given) {
  if (expected == NULL || given == NULL) {
    return false;
  }
  const size_t expected_len = strlen(expected);
  const size_t given_len = strlen(given);
  if (expected_len == 0 || expected_len != given_len) {
    return false;
  }
  unsigned char diff = 0;
  for (size_t i = 0; i < expected_len; i++) {
    diff |= (unsigned char)(expected[i] ^ given[i]);
  }
  return diff == 0;
}

void pb_web_admin_code_format(const uint8_t bytes[PB_WEB_ADMIN_CODE_LEN],
                              char out[PB_WEB_ADMIN_CODE_LEN + 1]) {
  for (size_t i = 0; i < PB_WEB_ADMIN_CODE_LEN; i++) {
    out[i] = ADMIN_ALPHABET[bytes[i] & 0x1FU];
  }
  out[PB_WEB_ADMIN_CODE_LEN] = 0;
}

bool pb_web_admin_code_matches(const char *expected, const char *given) {
  if (expected == NULL || given == NULL) {
    return false;
  }
  const size_t expected_len = strlen(expected);
  const size_t given_len = strlen(given);
  if (expected_len == 0 || expected_len != given_len) {
    return false;
  }
  unsigned char diff = 0;
  for (size_t i = 0; i < expected_len; i++) {
    diff |= (unsigned char)(expected[i] ^ upper_ascii(given[i]));
  }
  return diff == 0;
}

static int base64_value(char c) {
  if (c >= 'A' && c <= 'Z') {
    return c - 'A';
  }
  if (c >= 'a' && c <= 'z') {
    return c - 'a' + 26;
  }
  if (c >= '0' && c <= '9') {
    return c - '0' + 52;
  }
  if (c == '+') {
    return 62;
  }
  if (c == '/') {
    return 63;
  }
  return -1;
}

bool pb_web_basic_password(const char *header, char *out, size_t cap) {
  if (header == NULL || out == NULL || cap == 0) {
    return false;
  }
  while (*header == ' ' || *header == '\t') {
    header++;
  }
  if (strlen(header) < 6) {
    return false;
  }
  static const char scheme[] = "BASIC";
  for (size_t i = 0; i < 5; i++) {
    if (upper_ascii(header[i]) != scheme[i]) {
      return false;
    }
  }
  if (header[5] != ' ' && header[5] != '\t') {
    return false;
  }
  const char *encoded = header + 6;
  while (*encoded == ' ' || *encoded == '\t') {
    encoded++;
  }
  size_t encoded_len = strlen(encoded);
  while (encoded_len > 0 && (encoded[encoded_len - 1] == ' ' || encoded[encoded_len - 1] == '\t')) {
    encoded_len--;
  }
  if (encoded_len == 0 || encoded_len % 4 != 0 || encoded_len > 252) {
    return false;
  }
  char decoded[192] = {};
  size_t decoded_len = 0;
  for (size_t i = 0; i < encoded_len; i += 4) {
    const int v0 = base64_value(encoded[i]);
    const int v1 = base64_value(encoded[i + 1]);
    if (v0 < 0 || v1 < 0) {
      return false;
    }
    const int v2 = encoded[i + 2] == '=' ? -2 : base64_value(encoded[i + 2]);
    const int v3 = encoded[i + 3] == '=' ? -2 : base64_value(encoded[i + 3]);
    if (v2 == -1 || v3 == -1) {
      return false;
    }
    if (v2 == -2 && v3 != -2) {
      return false;
    }
    if (i + 4 < encoded_len && (v2 == -2 || v3 == -2)) {
      return false;
    }
    if (v2 == -2) {
      if (decoded_len + 1 >= sizeof(decoded)) {
        return false;
      }
      decoded[decoded_len++] = (char)((v0 << 2) | (v1 >> 4));
    } else if (v3 == -2) {
      if (decoded_len + 2 >= sizeof(decoded)) {
        return false;
      }
      decoded[decoded_len++] = (char)((v0 << 2) | (v1 >> 4));
      decoded[decoded_len++] = (char)(((v1 & 0x0F) << 4) | (v2 >> 2));
    } else {
      if (decoded_len + 3 >= sizeof(decoded)) {
        return false;
      }
      decoded[decoded_len++] = (char)((v0 << 2) | (v1 >> 4));
      decoded[decoded_len++] = (char)(((v1 & 0x0F) << 4) | (v2 >> 2));
      decoded[decoded_len++] = (char)(((v2 & 0x03) << 6) | v3);
    }
  }
  decoded[decoded_len] = 0;
  const char *colon = strchr(decoded, ':');
  if (colon == NULL) {
    return false;
  }
  const char *password = colon + 1;
  const size_t password_len = strlen(password);
  if (password_len == 0 || password_len >= cap) {
    return false;
  }
  memcpy(out, password, password_len + 1);
  return true;
}

bool pb_web_url_changed(const char *old_url, const char *new_url) {
  if (old_url == NULL) {
    old_url = "";
  }
  if (new_url == NULL) {
    new_url = "";
  }
  return strcmp(old_url, new_url) != 0;
}
