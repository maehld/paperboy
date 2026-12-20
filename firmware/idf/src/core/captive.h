// Captive portal for Wi-Fi provisioning when no credentials are stored:
// SoftAP paperboy-<mac suffix>, DNS hijack and a small HTTP form that writes
// wifi_ssid and wifi_pass to NVS.
#pragma once

#include <string>

void captive_start();
void captive_stop();
bool captive_active();
std::string captive_ssid();
