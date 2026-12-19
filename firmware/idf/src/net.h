// Wi-Fi station, SNTP clock for https and the Paperboy HTTP calls.
#pragma once

#include <cstddef>
#include <cstdint>
#include <string>

#include "provision.h"

void net_init();
bool net_connect(const Provision &prov, bool fast_reconnect, uint32_t timeout_ms = 20000);
bool net_connected();
int net_rssi();
std::string net_ip();
bool net_wait_for_clock(const std::string &base, uint32_t timeout_ms = 10000);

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

// force_qoi requests ?format=qoi even in a raw gray4 build (expose overlays
// and per-patch images are always QOI).
ImageResult net_download_image(const std::string &base, const std::string &path, const std::string &key, uint8_t *buf,
                               size_t cap, size_t &out_len, int &http_status, bool force_qoi = false);
