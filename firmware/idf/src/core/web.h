// Shared device web UI on port 80: the captive provisioning form while the
// SoftAP runs and the station UI with URL editing, Wi-Fi forget and
// diagnostics while the device is awake.
#pragma once

#include <cstdint>

void web_start();
void web_stop();
uint32_t web_last_activity_ms();
bool web_take_sleep_request();
bool web_take_signal_request();
bool web_take_restart_request();
bool web_take_reset_request();
