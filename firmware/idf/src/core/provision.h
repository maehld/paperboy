// Serial provisioning: Wi-Fi, Paperboy URL and device key are stored in NVS
// and written over UART0 as text lines. A captive portal, Improv or web UI is
// later production work (#765).
#pragma once

#include <string>

struct Provision {
  std::string wifi_ssid;
  std::string wifi_pass;
  std::string url;
  std::string key;
};

void provision_init();
Provision provision_get();
bool provision_poll();  // true when a serial command changed the configuration

bool provision_set_key(const std::string &key);
void provision_clear_key();
void provision_clear_all();
