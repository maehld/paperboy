// Provisioning settings in NVS: Wi-Fi credentials, Paperboy URL and device
// key. Serial CLI, Improv serial and the captive portal write the same keys.
#pragma once

#include <cstdint>
#include <string>

struct Provision {
  std::string wifi_ssid;
  std::string wifi_pass;
  std::string url;
  std::string key;
};

void provision_init();
Provision provision_get();
bool provision_poll();  // true when a serial, Improv or portal command changed the configuration

bool provision_set_key(const std::string &key);
void provision_clear_key();
void provision_clear_all();
void provision_set_wifi(const std::string &ssid, const std::string &password);
void provision_clear_wifi();
void provision_set_url(const std::string &url);
uint32_t provision_last_activity_ms();
