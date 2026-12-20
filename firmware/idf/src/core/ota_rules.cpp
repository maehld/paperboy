// Manifest name and version rules matching Go's ident.Valid and semver.Parse
// (ADR 0234). Kept C-compatible so the host test runs the same code.
#include "ota_rules.h"

static bool is_digit(char c) { return c >= '0' && c <= '9'; }

static bool is_identifier_char(char c) {
  return is_digit(c) || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '-';
}

bool pb_ota_valid_name(const char *s, size_t len) {
  if (len == 0 || len > 40) {
    return false;
  }
  for (size_t i = 0; i < len; i++) {
    const char c = s[i];
    if (!(is_digit(c) || (c >= 'a' && c <= 'z') || c == '-')) {
      return false;
    }
  }
  return true;
}

bool pb_ota_valid_version(const char *s, size_t len) {
  if (len == 0) {
    return false;
  }
  size_t dash = len;
  for (size_t i = 0; i < len; i++) {
    if (s[i] == '-') {
      dash = i;
      break;
    }
  }
  const size_t main_len = dash;
  if (main_len == 0) {
    return false;
  }
  size_t start = 0;
  for (;;) {
    size_t dot = start;
    while (dot < main_len && s[dot] != '.') {
      dot++;
    }
    const size_t part_len = dot - start;
    if (part_len == 0 || part_len > 9) {
      return false;
    }
    for (size_t i = start; i < dot; i++) {
      if (!is_digit(s[i])) {
        return false;
      }
    }
    if (dot == main_len) {
      break;
    }
    start = dot + 1;
  }
  if (dash < len) {
    const size_t suffix_start = dash + 1;
    if (suffix_start >= len) {
      return false;
    }
    start = suffix_start;
    for (;;) {
      size_t dot = start;
      while (dot < len && s[dot] != '.') {
        dot++;
      }
      const size_t id_len = dot - start;
      if (id_len == 0 || id_len > 32) {
        return false;
      }
      for (size_t i = start; i < dot; i++) {
        if (!is_identifier_char(s[i])) {
          return false;
        }
      }
      if (dot == len) {
        break;
      }
      start = dot + 1;
    }
  }
  return true;
}
