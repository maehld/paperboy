// Wi-Fi station, SNTP clock for https and the Paperboy HTTP calls.
#pragma once

#include <cstddef>
#include <cstdint>
#include <string>
#include <vector>

#include "provision.h"

void net_init();
bool net_connect(const Provision &prov, bool fast_reconnect, uint32_t timeout_ms = 20000);
// Drops an existing connection and connects with the given credentials.
bool net_force_connect(const Provision &prov, uint32_t timeout_ms = 15000);
bool net_connected();
bool net_uses(const Provision &prov);
void net_disconnect_station();
int net_rssi();
std::string net_ip();
bool net_wait_for_clock(const std::string &base, uint32_t timeout_ms = 10000);

// Provisioning access point for the captive portal.
struct NetScanEntry {
  std::string ssid;
  int rssi = -127;
  bool auth = false;
};
bool net_portal_start(const std::string &ssid);
void net_portal_stop();
bool net_portal_active();
std::string net_portal_ip();
std::vector<NetScanEntry> net_scan_wifi(uint32_t timeout_ms = 6000);

enum class RegisterResult {
  Registered,
  Pairing,
  Unknown,
  Failed,
};

RegisterResult net_register(const std::string &base, const std::string &mac, uint32_t session, std::string &key,
                            std::string &pair_code, int &http_status);

enum class SyncResult {
  Ok,
  Unauthorized,
  Failed,
};

SyncResult net_sync(const std::string &base, const std::string &key, const std::string &body, std::string &answer,
                    int &http_status);

enum class ImageResult {
  Ok,
  HttpError,
  TooLarge,
  NetworkError,
};

// Downloads a page, overlay or patch as QOI (ADR 0072).
ImageResult net_download_image(const std::string &base, const std::string &path, const std::string &key, uint8_t *buf,
                               size_t cap, size_t &out_len, int &http_status);

enum class TextPollResult {
  Ok,
  Unchanged,
  Unauthorized,
  Failed,
};

// Polls GET /api/device/text?shown=<shown> for a text display (ADR 0044, 0045).
// An unchanged page answers 204 (or 304 with ETag) and is not a failure.
TextPollResult net_text_poll(const std::string &base, const std::string &key, const std::string &shown,
                             std::string &answer, int &http_status);
