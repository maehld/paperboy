// Provisioning settings in NVS: Wi-Fi credentials, Paperboy URL, device key
// and the device web UI admin code. Serial CLI, Improv serial and the captive
// portal write the same keys.
#pragma once

#include <cstdint>
#include <string>

struct Provision {
  std::string wifi_ssid;
  std::string wifi_pass;
  std::string url;
  std::string key;
  std::string web_code;
};

void provision_init();
Provision provision_get();
bool provision_poll();  // true when a serial, Improv or portal command changed the configuration

bool provision_set_key(const std::string &key);
void provision_clear_key();
void provision_clear_all();
bool provision_set_wifi(const std::string &ssid, const std::string &password, bool notify = true);
bool provision_clear_wifi(bool notify = true);
bool provision_factory_reset(bool notify = true);
bool provision_set_url(const std::string &url, bool notify = true);
void provision_notify_changed();
uint32_t provision_last_activity_ms();
