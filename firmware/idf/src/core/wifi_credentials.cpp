#include "wifi_credentials.h"

#include <string.h>

bool pb_wifi_copy_credentials(char *ssid, size_t ssid_cap, const char *ssid_value, size_t ssid_len,
                              char *password, size_t password_cap, const char *password_value,
                              size_t password_len) {
  if (ssid_len > ssid_cap || password_len > password_cap) {
    return false;
  }
  if (ssid_cap > 0) {
    memset(ssid, 0, ssid_cap);
  }
  if (password_cap > 0) {
    memset(password, 0, password_cap);
  }
  if (ssid_len > 0) {
    memcpy(ssid, ssid_value, ssid_len);
  }
  if (password_len > 0) {
    memcpy(password, password_value, password_len);
  }
  return true;
}
