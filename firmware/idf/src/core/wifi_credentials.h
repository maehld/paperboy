// Wi-Fi credential copy into the fixed ESP-IDF station fields. Kept
// C-compatible so the host check runs the same code.
#pragma once

#include <stdbool.h>
#include <stddef.h>

#ifdef __cplusplus
extern "C" {
#endif

#define PB_WIFI_SSID_MAX 32U
#define PB_WIFI_PASSWORD_MAX 64U

// Copies ssid_len and password_len bytes into ssid and password. Both fields
// are zeroed first, so shorter values end with a NUL. Full-length values keep
// all bytes and are not NUL terminated. Returns false without copying when a
// value is longer than its field.
bool pb_wifi_copy_credentials(char *ssid, size_t ssid_cap, const char *ssid_value, size_t ssid_len,
                              char *password, size_t password_cap, const char *password_value,
                              size_t password_len);

#ifdef __cplusplus
}
#endif
