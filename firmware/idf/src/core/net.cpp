#include "net.h"

#include <cstdio>
#include <atomic>
#include <cstring>
#include <mutex>
#include <string>

#include <esp_crt_bundle.h>
#include <esp_event.h>
#include <esp_http_client.h>
#include <esp_log.h>
#include <esp_netif.h>
#include <esp_sntp.h>
#include <esp_wifi.h>
#include <freertos/FreeRTOS.h>
#include <freertos/event_groups.h>
#include <freertos/task.h>

#include "board.h"
#include "proto.h"
#include "version.h"
#include "wifi_credentials.h"

namespace {

constexpr const char *TAG = "net";
constexpr int BIT_STARTED = BIT0;
constexpr int BIT_GOT_IP = BIT1;
constexpr int BIT_DISCONNECTED = BIT2;
constexpr int BIT_SCAN_DONE = BIT3;
// Server answers share one buffer in BSS. Paperboy bounds a text answer to
// 12 KiB (docs/design/03-devices.md); the buffer leaves room for the sync
// envelope around it.
constexpr size_t RESPONSE_MAX = 16 * 1024;
char g_response[RESPONSE_MAX];

EventGroupHandle_t g_events = nullptr;
std::mutex g_scan_mutex;
std::mutex g_state_mutex;
esp_netif_t *g_netif = nullptr;
esp_netif_t *g_ap_netif = nullptr;
bool g_initialized = false;
std::atomic<bool> g_connected {false};
std::atomic<uint8_t> g_disconnect_reason {0};
bool g_portal_active = false;
bool g_sntp_started = false;
std::string g_ip;
std::string g_connected_ssid;
std::string g_connected_pass;

struct CaptureCtx {
  char *data;
  size_t cap;
  size_t len;
  bool overflow;
  bool string_mode;
};

esp_err_t http_event_handler(esp_http_client_event_t *evt) {
  auto *ctx = static_cast<CaptureCtx *>(evt->user_data);
  if (ctx == nullptr) {
    return ESP_OK;
  }
  if (evt->event_id == HTTP_EVENT_ON_DATA && evt->data != nullptr && evt->data_len > 0) {
    const size_t want = static_cast<size_t>(evt->data_len);
    const size_t limit = ctx->string_mode ? (ctx->cap - 1) : ctx->cap;
    if (ctx->len + want > limit) {
      ctx->overflow = true;
      return ESP_OK;
    }
    std::memcpy(ctx->data + ctx->len, evt->data, want);
    ctx->len += want;
  }
  return ESP_OK;
}

void mark_station_disconnected() {
  g_connected = false;
  std::lock_guard<std::mutex> lock(g_state_mutex);
  g_ip.clear();
  g_connected_ssid.clear();
  g_connected_pass.clear();
}

bool station_credentials_match(const Provision &prov) {
  std::lock_guard<std::mutex> lock(g_state_mutex);
  return g_connected_ssid == prov.wifi_ssid && g_connected_pass == prov.wifi_pass;
}

void wifi_event_handler(void *arg, esp_event_base_t event_base, int32_t event_id, void *event_data) {
  (void) arg;
  if (event_base == WIFI_EVENT && event_id == WIFI_EVENT_STA_START) {
    xEventGroupSetBits(g_events, BIT_STARTED);
  } else if (event_base == WIFI_EVENT && event_id == WIFI_EVENT_STA_DISCONNECTED) {
    auto *event = static_cast<wifi_event_sta_disconnected_t *>(event_data);
    g_disconnect_reason.store(event != nullptr ? event->reason : 0);
    mark_station_disconnected();
    xEventGroupSetBits(g_events, BIT_DISCONNECTED);
  } else if (event_base == WIFI_EVENT && event_id == WIFI_EVENT_STA_STOP) {
    mark_station_disconnected();
    xEventGroupSetBits(g_events, BIT_DISCONNECTED);
  } else if (event_base == WIFI_EVENT && event_id == WIFI_EVENT_SCAN_DONE) {
    xEventGroupSetBits(g_events, BIT_SCAN_DONE);
  } else if (event_base == IP_EVENT && event_id == IP_EVENT_STA_GOT_IP) {
    auto *event = static_cast<ip_event_got_ip_t *>(event_data);
    char ip[16];
    esp_ip4addr_ntoa(&event->ip_info.ip, ip, sizeof(ip));
    {
      std::lock_guard<std::mutex> lock(g_state_mutex);
      g_ip = ip;
    }
    g_connected = true;
    xEventGroupSetBits(g_events, BIT_GOT_IP);
  }
}

void configure_http(esp_http_client_config_t &cfg, const char *url, esp_http_client_method_t method, int timeout_ms) {
  std::memset(&cfg, 0, sizeof(cfg));
  cfg.url = url;
  cfg.method = method;
  cfg.timeout_ms = timeout_ms;
  cfg.crt_bundle_attach = esp_crt_bundle_attach;
  cfg.buffer_size = 2048;
  cfg.buffer_size_tx = 1024;
}

bool http_post_json(const std::string &url, const std::string &key, const std::string &body, char *response,
                    size_t response_cap, size_t &response_len, int &status) {
  esp_http_client_config_t cfg;
  configure_http(cfg, url.c_str(), HTTP_METHOD_POST, 15000);
  CaptureCtx ctx = {response, response_cap, 0, false, true};
  cfg.event_handler = http_event_handler;
  cfg.user_data = &ctx;
  esp_http_client_handle_t client = esp_http_client_init(&cfg);
  if (client == nullptr) {
    return false;
  }
  esp_http_client_set_header(client, "Content-Type", "application/json");
  if (!key.empty()) {
    std::string auth = "Bearer " + key;
    esp_http_client_set_header(client, "Authorization", auth.c_str());
  }
  esp_http_client_set_post_field(client, body.c_str(), static_cast<int>(body.size()));
  esp_err_t err = esp_http_client_perform(client);
  status = esp_http_client_get_status_code(client);
  esp_http_client_cleanup(client);
  if (err != ESP_OK || ctx.overflow) {
    return false;
  }
  if (ctx.cap > 0) {
    ctx.data[ctx.len] = 0;
  }
  response_len = ctx.len;
  return true;
}

bool wait_connected(uint32_t timeout_ms) {
  const uint32_t start = pb_millis();
  uint32_t elapsed = 0;
  while (elapsed < timeout_ms) {
    const uint32_t left = timeout_ms - elapsed;
    const EventBits_t bits = xEventGroupWaitBits(g_events, BIT_GOT_IP | BIT_DISCONNECTED, pdTRUE, pdFALSE,
                                                 pdMS_TO_TICKS(left < 100 ? left : 100));
    if (bits & BIT_GOT_IP) {
      return true;
    }
    if (bits & BIT_DISCONNECTED) {
      return false;
    }
    elapsed = pb_millis() - start;
  }
  return false;
}

bool fill_station_config(wifi_config_t &cfg, const Provision &prov) {
  std::memset(&cfg, 0, sizeof(cfg));
  if (!pb_wifi_copy_credentials(reinterpret_cast<char *>(cfg.sta.ssid), sizeof(cfg.sta.ssid),
                                prov.wifi_ssid.data(), prov.wifi_ssid.size(),
                                reinterpret_cast<char *>(cfg.sta.password), sizeof(cfg.sta.password),
                                prov.wifi_pass.data(), prov.wifi_pass.size())) {
    ESP_LOGW(TAG, "Wi-Fi credentials exceed %u byte SSID or %u character password",
             static_cast<unsigned>(PB_WIFI_SSID_MAX), static_cast<unsigned>(PB_WIFI_PASSWORD_MAX));
    return false;
  }
  cfg.sta.threshold.authmode = WIFI_AUTH_OPEN;
  cfg.sta.pmf_cfg.capable = true;
  cfg.sta.pmf_cfg.required = false;
  return true;
}

void record_ap() {
  wifi_ap_record_t ap = {};
  if (esp_wifi_sta_get_ap_info(&ap) == ESP_OK) {
    pb_wifi_cache_set(ap.bssid, ap.primary);
  }
}

}  // namespace

void net_init() {
  if (g_initialized) {
    return;
  }
  g_events = xEventGroupCreate();
  esp_err_t err = esp_netif_init();
  if (err != ESP_OK && err != ESP_ERR_INVALID_STATE) {
    ESP_LOGW(TAG, "esp_netif_init failed: %s", esp_err_to_name(err));
  }
  err = esp_event_loop_create_default();
  if (err != ESP_OK && err != ESP_ERR_INVALID_STATE) {
    ESP_LOGW(TAG, "default event loop failed: %s", esp_err_to_name(err));
  }
  g_netif = esp_netif_create_default_wifi_sta();
  wifi_init_config_t init_cfg = WIFI_INIT_CONFIG_DEFAULT();
  err = esp_wifi_init(&init_cfg);
  if (err != ESP_OK) {
    ESP_LOGE(TAG, "esp_wifi_init failed: %s", esp_err_to_name(err));
    return;
  }
  esp_event_handler_instance_register(WIFI_EVENT, ESP_EVENT_ANY_ID, wifi_event_handler, nullptr, nullptr);
  esp_event_handler_instance_register(IP_EVENT, IP_EVENT_STA_GOT_IP, wifi_event_handler, nullptr, nullptr);
  esp_wifi_set_mode(WIFI_MODE_STA);
  esp_wifi_set_ps(WIFI_PS_MIN_MODEM);
  err = esp_wifi_start();
  if (err != ESP_OK) {
    ESP_LOGE(TAG, "esp_wifi_start failed: %s", esp_err_to_name(err));
  }
  xEventGroupWaitBits(g_events, BIT_STARTED, pdFALSE, pdFALSE, pdMS_TO_TICKS(2000));
  g_initialized = true;
}

namespace {

bool connect_station(const Provision &prov, bool fast_reconnect, uint32_t timeout_ms, bool force_reconnect) {
  if (prov.wifi_ssid.empty()) {
    return false;
  }
  if (g_portal_active) {
    net_portal_stop();
  }
  if (!g_initialized) {
    net_init();
  }
  if (!g_initialized) {
    return false;
  }
  if (g_connected) {
    if (!force_reconnect && station_credentials_match(prov)) {
      return true;
    }
    g_connected = false;
    esp_wifi_disconnect();
    vTaskDelay(pdMS_TO_TICKS(50));
  }
  if (force_reconnect) {
    fast_reconnect = false;
  }
  {
    std::lock_guard<std::mutex> lock(g_state_mutex);
    g_ip.clear();
  }
  const uint32_t start = pb_millis();
  const uint32_t deadline = start + timeout_ms;
  uint8_t bssid[6] = {};
  uint8_t channel = 0;
  const bool have_cache = fast_reconnect && pb_wifi_cache_get(bssid, channel);

  // Retry a disconnect or a stale disconnect event from the previous mode while
  // the deadline leaves time. A single disconnect must not abort provisioning
  // with "no Wi-Fi connection" on a transient condition.
  constexpr int kMaxAttempts = 3;
  for (int attempt = 0; attempt < kMaxAttempts; attempt++) {
    const bool cache_attempt = have_cache && attempt == 0;
    wifi_config_t cfg;
    if (!fill_station_config(cfg, prov)) {
      return false;
    }
    if (cache_attempt) {
      cfg.sta.bssid_set = true;
      std::memcpy(cfg.sta.bssid, bssid, 6);
      cfg.sta.channel = channel;
      cfg.sta.scan_method = WIFI_FAST_SCAN;
    }
    esp_err_t err = esp_wifi_set_config(WIFI_IF_STA, &cfg);
    if (err != ESP_OK) {
      ESP_LOGW(TAG, "Wi-Fi config failed: %s", esp_err_to_name(err));
      return false;
    }
    esp_wifi_disconnect();
    vTaskDelay(pdMS_TO_TICKS(50));
    xEventGroupClearBits(g_events, BIT_GOT_IP | BIT_DISCONNECTED);
    g_disconnect_reason.store(0);
    {
      std::lock_guard<std::mutex> lock(g_state_mutex);
      g_connected_ssid = prov.wifi_ssid;
      g_connected_pass = prov.wifi_pass;
    }
    err = esp_wifi_connect();
    if (err != ESP_OK) {
      ESP_LOGW(TAG, "Wi-Fi connect attempt %d failed: %s", attempt + 1, esp_err_to_name(err));
      if (cache_attempt) {
        pb_wifi_cache_clear();
        ESP_LOGW(TAG, "fast reconnect failed, scanning");
      }
      if (pb_millis() >= deadline) {
        break;
      }
      vTaskDelay(pdMS_TO_TICKS(100));
      continue;
    }
    const uint32_t now = pb_millis();
    if (now >= deadline) {
      break;
    }
    uint32_t wait_ms = deadline - now;
    if (cache_attempt && wait_ms > 6000) {
      wait_ms = 6000;
    }
    if (wait_connected(wait_ms)) {
      record_ap();
      ESP_LOGI(TAG, "Wi-Fi connected to %s, IP %s", prov.wifi_ssid.c_str(), net_ip().c_str());
      return true;
    }
    const uint8_t reason = g_disconnect_reason.load();
    if (reason != 0) {
      ESP_LOGW(TAG, "Wi-Fi connect attempt %d failed: reason %u", attempt + 1, reason);
    } else {
      ESP_LOGW(TAG, "Wi-Fi connect attempt %d timed out", attempt + 1);
    }
    if (cache_attempt) {
      // The cached access point failed: fall back to a full scan.
      pb_wifi_cache_clear();
      ESP_LOGW(TAG, "fast reconnect failed, scanning");
      esp_wifi_disconnect();
    }
    if (pb_millis() >= deadline) {
      break;
    }
    vTaskDelay(pdMS_TO_TICKS(100));
  }
  mark_station_disconnected();
  return false;
}

}  // namespace

bool net_connect(const Provision &prov, bool fast_reconnect, uint32_t timeout_ms) {
  return connect_station(prov, fast_reconnect, timeout_ms, false);
}

bool net_force_connect(const Provision &prov, uint32_t timeout_ms) {
  return connect_station(prov, false, timeout_ms, true);
}

bool net_connected() { return g_connected; }

bool net_uses(const Provision &prov) {
  return g_connected && station_credentials_match(prov);
}

void net_disconnect_station() {
  std::lock_guard<std::mutex> lock(g_scan_mutex);
  if (!g_initialized) {
    return;
  }
  esp_wifi_disconnect();
  wifi_config_t empty_cfg = {};
  const esp_err_t err = esp_wifi_set_config(WIFI_IF_STA, &empty_cfg);
  if (err != ESP_OK) {
    ESP_LOGW(TAG, "Wi-Fi station config clear failed: %s", esp_err_to_name(err));
  }
  pb_wifi_cache_clear();
  mark_station_disconnected();
}

bool net_portal_start(const std::string &ssid) {
  std::lock_guard<std::mutex> lock(g_scan_mutex);
  if (g_portal_active) {
    return true;
  }
  if (!g_initialized) {
    net_init();
  }
  if (!g_initialized || ssid.empty() || ssid.size() > 32) {
    return false;
  }
  if (g_ap_netif == nullptr) {
    g_ap_netif = esp_netif_create_default_wifi_ap();
    if (g_ap_netif == nullptr) {
      ESP_LOGE(TAG, "AP netif creation failed");
      return false;
    }
    // Offer the hotspot address as DNS so every name reaches the portal.
    esp_netif_ip_info_t ap_ip = {};
    if (esp_netif_get_ip_info(g_ap_netif, &ap_ip) == ESP_OK) {
      esp_netif_dhcps_stop(g_ap_netif);
      uint8_t dns_offer = 1;
      esp_netif_dhcps_option(g_ap_netif, ESP_NETIF_OP_SET, ESP_NETIF_DOMAIN_NAME_SERVER, &dns_offer,
                             sizeof(dns_offer));
      esp_netif_dns_info_t dns = {};
      dns.ip.type = ESP_IPADDR_TYPE_V4;
      dns.ip.u_addr.ip4.addr = ap_ip.ip.addr;
      esp_netif_set_dns_info(g_ap_netif, ESP_NETIF_DNS_MAIN, &dns);
      esp_netif_dhcps_start(g_ap_netif);
    }
  }
  esp_err_t err = esp_wifi_set_mode(WIFI_MODE_APSTA);
  if (err != ESP_OK) {
    ESP_LOGW(TAG, "Wi-Fi APSTA mode failed: %s", esp_err_to_name(err));
    return false;
  }
  wifi_config_t ap_cfg = {};
  std::memcpy(ap_cfg.ap.ssid, ssid.data(), ssid.size());
  if (ssid.size() < sizeof(ap_cfg.ap.ssid)) {
    ap_cfg.ap.ssid[ssid.size()] = 0;
  }
  ap_cfg.ap.ssid_len = static_cast<uint8_t>(ssid.size());
  ap_cfg.ap.channel = 1;
  ap_cfg.ap.authmode = WIFI_AUTH_OPEN;
  ap_cfg.ap.max_connection = 4;
  ap_cfg.ap.pmf_cfg.required = false;
  err = esp_wifi_set_config(WIFI_IF_AP, &ap_cfg);
  if (err != ESP_OK) {
    ESP_LOGW(TAG, "Wi-Fi AP config failed: %s", esp_err_to_name(err));
    esp_wifi_set_mode(WIFI_MODE_STA);
    return false;
  }
  g_portal_active = true;
  ESP_LOGI(TAG, "provisioning AP started: %s at %s", ssid.c_str(), net_portal_ip().c_str());
  return true;
}

void net_portal_stop() {
  std::lock_guard<std::mutex> lock(g_scan_mutex);
  if (!g_portal_active) {
    return;
  }
  g_portal_active = false;
  const esp_err_t err = esp_wifi_set_mode(WIFI_MODE_STA);
  if (err != ESP_OK) {
    ESP_LOGW(TAG, "Wi-Fi station mode failed: %s", esp_err_to_name(err));
  }
  vTaskDelay(pdMS_TO_TICKS(50));
}

bool net_portal_active() { return g_portal_active; }

std::string net_portal_ip() {
  if (g_ap_netif != nullptr) {
    esp_netif_ip_info_t info = {};
    if (esp_netif_get_ip_info(g_ap_netif, &info) == ESP_OK && info.ip.addr != 0) {
      char ip[16];
      esp_ip4addr_ntoa(&info.ip, ip, sizeof(ip));
      return std::string(ip);
    }
  }
  return "192.168.4.1";
}

std::vector<NetScanEntry> net_scan_wifi(uint32_t timeout_ms) {
  std::vector<NetScanEntry> out;
  std::lock_guard<std::mutex> lock(g_scan_mutex);
  if (!g_initialized) {
    net_init();
  }
  if (!g_initialized) {
    return out;
  }
  if (timeout_ms == 0) {
    timeout_ms = 6000;
  }
  wifi_scan_config_t scan_cfg = {};
  scan_cfg.show_hidden = false;
  scan_cfg.scan_type = WIFI_SCAN_TYPE_ACTIVE;
  scan_cfg.scan_time.active.min = 100;
  scan_cfg.scan_time.active.max = 300;
  xEventGroupClearBits(g_events, BIT_SCAN_DONE);
  esp_err_t err = esp_wifi_scan_start(&scan_cfg, false);
  if (err != ESP_OK) {
    ESP_LOGW(TAG, "Wi-Fi scan failed: %s", esp_err_to_name(err));
    return out;
  }
  const EventBits_t bits =
      xEventGroupWaitBits(g_events, BIT_SCAN_DONE, pdTRUE, pdFALSE, pdMS_TO_TICKS(timeout_ms));
  if ((bits & BIT_SCAN_DONE) == 0) {
    esp_wifi_scan_stop();
    vTaskDelay(pdMS_TO_TICKS(20));
    xEventGroupClearBits(g_events, BIT_SCAN_DONE);
    ESP_LOGW(TAG, "Wi-Fi scan timed out after %lu ms", static_cast<unsigned long>(timeout_ms));
    return out;
  }
  uint16_t count = 0;
  if (esp_wifi_scan_get_ap_num(&count) != ESP_OK || count == 0) {
    return out;
  }
  if (count > 24) {
    count = 24;
  }
  wifi_ap_record_t records[24] = {};
  if (esp_wifi_scan_get_ap_records(&count, records) != ESP_OK) {
    return out;
  }
  for (uint16_t i = 0; i < count; i++) {
    const char *name = reinterpret_cast<const char *>(records[i].ssid);
    if (name[0] == 0) {
      continue;
    }
    NetScanEntry entry;
    entry.ssid.assign(name, strnlen(name, sizeof(records[i].ssid)));
    entry.rssi = records[i].rssi;
    entry.auth = records[i].authmode != WIFI_AUTH_OPEN;
    bool duplicate = false;
    for (auto &existing : out) {
      if (existing.ssid == entry.ssid) {
        if (entry.rssi > existing.rssi) {
          existing = entry;
        }
        duplicate = true;
        break;
      }
    }
    if (!duplicate) {
      out.push_back(entry);
    }
  }
  return out;
}

int net_rssi() {
  wifi_ap_record_t ap = {};
  if (esp_wifi_sta_get_ap_info(&ap) == ESP_OK) {
    return ap.rssi;
  }
  return -127;
}

std::string net_ip() {
  if (g_netif != nullptr) {
    esp_netif_ip_info_t info = {};
    if (esp_netif_get_ip_info(g_netif, &info) == ESP_OK) {
      char ip[16];
      esp_ip4addr_ntoa(&info.ip, ip, sizeof(ip));
      return std::string(ip);
    }
  }
  std::lock_guard<std::mutex> lock(g_state_mutex);
  return g_ip;
}

bool net_wait_for_clock(const std::string &base, uint32_t timeout_ms) {
  if (!pb_needs_clock(base) || pb_clock_valid()) {
    return true;
  }
  if (!g_sntp_started) {
    esp_sntp_setoperatingmode(SNTP_OPMODE_POLL);
    esp_sntp_setservername(0, "pool.ntp.org");
    esp_sntp_setservername(1, "time.cloudflare.com");
    esp_sntp_init();
    g_sntp_started = true;
  }
  const uint32_t start = pb_millis();
  while (!pb_clock_valid() && pb_millis() - start < timeout_ms) {
    vTaskDelay(pdMS_TO_TICKS(200));
  }
  return pb_clock_valid();
}

RegisterResult net_register(const std::string &base, const std::string &mac, uint32_t session, std::string &key,
                            std::string &pair_code, int &http_status) {
  key.clear();
  pair_code.clear();
  http_status = 0;
  const std::string body = "{\"mac\":" + pb_json_string(mac) + ",\"hardware\":" + pb_json_string(PAPERBOY_HARDWARE) +
                           ",\"family\":" + pb_json_string(PB_FIRMWARE_FAMILY) +
                           ",\"firmware\":" + pb_json_string(PAPERBOY_FW_VERSION) +
                           ",\"session\":" + std::to_string(session) + "}";
  const std::string url = base + "/api/device/register";
  for (int attempt = 0; attempt < 3; attempt++) {
    char response[512] = {};
    size_t len = 0;
    int status = 0;
    const bool ok = http_post_json(url, "", body, response, sizeof(response), len, status);
    http_status = status;
    if (ok && status == 200) {
      std::string parsed_key;
      std::string parsed_code;
      pb_parse_register(response, parsed_key, parsed_code);
      if (!parsed_key.empty()) {
        key = parsed_key;
        return RegisterResult::Registered;
      }
      ESP_LOGW(TAG, "registration answer without key");
    } else if (status == 403) {
      std::string parsed_key;
      std::string code;
      pb_parse_register(response, parsed_key, code);
      if (!code.empty()) {
        pair_code = code;
        return RegisterResult::Pairing;
      }
      return RegisterResult::Unknown;
    } else if (ok) {
      ESP_LOGW(TAG, "registration refused: HTTP %d", status);
    } else {
      ESP_LOGW(TAG, "registration request failed");
    }
    if (attempt < 2) {
      vTaskDelay(pdMS_TO_TICKS(2000));
    }
  }
  return RegisterResult::Failed;
}

SyncResult net_sync(const std::string &base, const std::string &key, const std::string &body, std::string &answer,
                    int &http_status) {
  answer.clear();
  http_status = 0;
  const std::string url = base + "/api/device/sync";
  size_t len = 0;
  int status = 0;
  const bool ok = http_post_json(url, key, body, g_response, sizeof(g_response), len, status);
  http_status = status;
  if (ok && status == 200) {
    answer.assign(g_response, len);
    return SyncResult::Ok;
  }
  if (status == 401) {
    return SyncResult::Unauthorized;
  }
  if (ok) {
    ESP_LOGW(TAG, "sync: HTTP %d", status);
  } else {
    ESP_LOGW(TAG, "sync request failed");
  }
  return SyncResult::Failed;
}

ImageResult net_download_image(const std::string &base, const std::string &path, const std::string &key, uint8_t *buf,
                               size_t cap, size_t &out_len, int &http_status) {
  out_len = 0;
  http_status = 0;
  const std::string url = base + path + "?format=qoi";
  esp_http_client_config_t cfg;
  configure_http(cfg, url.c_str(), HTTP_METHOD_GET, 20000);
  CaptureCtx ctx = {reinterpret_cast<char *>(buf), cap, 0, false, false};
  cfg.event_handler = http_event_handler;
  cfg.user_data = &ctx;
  esp_http_client_handle_t client = esp_http_client_init(&cfg);
  if (client == nullptr) {
    return ImageResult::NetworkError;
  }
  std::string auth = "Bearer " + key;
  esp_http_client_set_header(client, "Authorization", auth.c_str());
  esp_err_t err = esp_http_client_perform(client);
  http_status = esp_http_client_get_status_code(client);
  esp_http_client_cleanup(client);
  if (err != ESP_OK) {
    return ImageResult::NetworkError;
  }
  if (http_status != 200) {
    return ImageResult::HttpError;
  }
  if (ctx.overflow) {
    return ImageResult::TooLarge;
  }
  out_len = ctx.len;
  return ImageResult::Ok;
}

TextPollResult net_text_poll(const std::string &base, const std::string &key, const std::string &shown,
                             std::string &answer, int &http_status) {
  answer.clear();
  http_status = 0;
  const std::string url = base + "/api/device/text?shown=" + shown;
  esp_http_client_config_t cfg;
  configure_http(cfg, url.c_str(), HTTP_METHOD_GET, 10000);
  CaptureCtx ctx = {g_response, sizeof(g_response), 0, false, true};
  cfg.event_handler = http_event_handler;
  cfg.user_data = &ctx;
  esp_http_client_handle_t client = esp_http_client_init(&cfg);
  if (client == nullptr) {
    return TextPollResult::Failed;
  }
  std::string auth = "Bearer " + key;
  esp_http_client_set_header(client, "Authorization", auth.c_str());
  const esp_err_t err = esp_http_client_perform(client);
  http_status = esp_http_client_get_status_code(client);
  esp_http_client_cleanup(client);
  if (err != ESP_OK) {
    return TextPollResult::Failed;
  }
  if (http_status == 204 || http_status == 304) {
    return TextPollResult::Unchanged;
  }
  if (http_status == 401) {
    return TextPollResult::Unauthorized;
  }
  if (http_status != 200 || ctx.overflow) {
    return TextPollResult::Failed;
  }
  g_response[ctx.len] = 0;
  answer.assign(g_response, ctx.len);
  return TextPollResult::Ok;
}
