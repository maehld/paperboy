#include "provision.h"

#include <atomic>
#include <cstdio>
#include <cstring>
#include <mutex>
#include <string>

#include <driver/uart.h>
#include <esp_log.h>
#include <esp_random.h>
#include <nvs.h>

#include "improv.h"
#include "proto.h"
#include "web_auth.h"
#include "wifi_credentials.h"

namespace {

constexpr const char *TAG = "provision";
constexpr const char *NVS_NAMESPACE = "paperboy";
constexpr size_t MAX_VALUE = 200;

Provision g_prov;
std::mutex g_prov_lock;
std::atomic<bool> g_config_changed {false};
std::atomic<uint32_t> g_last_activity_ms {0};
char g_line[256];
size_t g_line_len = 0;
bool g_uart_ready = false;
bool g_cr_pending = false;

std::string trim(const std::string &s) {
  size_t a = 0;
  while (a < s.size() && (s[a] == ' ' || s[a] == '\t' || s[a] == '\r' || s[a] == '\n')) {
    a++;
  }
  size_t b = s.size();
  while (b > a && (s[b - 1] == ' ' || s[b - 1] == '\t' || s[b - 1] == '\r' || s[b - 1] == '\n')) {
    b--;
  }
  return s.substr(a, b - a);
}

bool nvs_read(const char *key, std::string &out) {
  out.clear();
  nvs_handle_t handle;
  if (nvs_open(NVS_NAMESPACE, NVS_READONLY, &handle) != ESP_OK) {
    return false;
  }
  size_t len = 0;
  esp_err_t err = nvs_get_str(handle, key, nullptr, &len);
  if (err == ESP_OK && len > 0 && len <= MAX_VALUE + 1) {
    char buf[MAX_VALUE + 1] = {};
    err = nvs_get_str(handle, key, buf, &len);
    if (err == ESP_OK) {
      out = buf;
    }
  }
  nvs_close(handle);
  return !out.empty();
}

bool nvs_write(const char *key, const std::string &value) {
  if (value.size() > MAX_VALUE) {
    ESP_LOGW(TAG, "saving %s failed: value too long", key);
    return false;
  }
  nvs_handle_t handle;
  esp_err_t err = nvs_open(NVS_NAMESPACE, NVS_READWRITE, &handle);
  if (err != ESP_OK) {
    ESP_LOGW(TAG, "nvs_open failed: %s", esp_err_to_name(err));
    return false;
  }
  if (value.empty()) {
    err = nvs_erase_key(handle, key);
    if (err == ESP_ERR_NVS_NOT_FOUND) {
      err = ESP_OK;
    }
  } else {
    err = nvs_set_str(handle, key, value.c_str());
  }
  if (err == ESP_OK) {
    err = nvs_commit(handle);
  }
  nvs_close(handle);
  if (err != ESP_OK) {
    ESP_LOGW(TAG, "saving %s failed: %s", key, esp_err_to_name(err));
    return false;
  }
  return true;
}

std::string make_web_code() {
  uint8_t bytes[PB_WEB_ADMIN_CODE_LEN] = {};
  size_t pos = 0;
  while (pos < sizeof(bytes)) {
    uint32_t word = esp_random();
    for (size_t i = 0; i < 4 && pos < sizeof(bytes); i++) {
      bytes[pos++] = static_cast<uint8_t>(word & 0xFFU);
      word >>= 8;
    }
  }
  char out[PB_WEB_ADMIN_CODE_LEN + 1] = {};
  pb_web_admin_code_format(bytes, out);
  return std::string(out);
}

// Reads one Wi-Fi argument: a quoted string may contain spaces; an unquoted
// value ends at the next whitespace.
bool read_wifi_token(const std::string &s, size_t &pos, std::string &out) {
  out.clear();
  while (pos < s.size() && (s[pos] == ' ' || s[pos] == '\t')) {
    pos++;
  }
  if (pos >= s.size()) {
    return false;
  }
  if (s[pos] == '"') {
    pos++;
    bool closed = false;
    while (pos < s.size()) {
      const char c = s[pos++];
      if (c == '\\' && pos < s.size()) {
        out += s[pos++];
        continue;
      }
      if (c == '"') {
        closed = true;
        break;
      }
      out += c;
    }
    if (!closed) {
      return false;
    }
  } else {
    while (pos < s.size() && s[pos] != ' ' && s[pos] != '\t') {
      out += s[pos++];
    }
  }
  return !out.empty();
}

void print_usage() {
  printf(
      "commands:\n"
      "  wifi <ssid> <password>  save Wi-Fi credentials (quote values with spaces)\n"
      "  url <paperboy-url>      save the Paperboy base URL\n"
      "  show                    show the stored settings\n"
      "  clear                   erase Wi-Fi, URL and device key\n");
  fflush(stdout);
}

void print_show() {
  Provision p = provision_get();
  printf("wifi_ssid: %s\n", p.wifi_ssid.c_str());
  printf("wifi_password: %s\n", p.wifi_pass.c_str());
  printf("url: %s\n", p.url.c_str());
  printf("key: %s\n", p.key.empty() ? "(none)" : p.key.c_str());
  printf("web_code: %s\n", p.web_code.empty() ? "(none)" : p.web_code.c_str());
  fflush(stdout);
}

bool handle_line(const std::string &raw) {
  std::string line = trim(raw);
  if (line.empty()) {
    return false;
  }
  if (line == "show") {
    print_show();
    return false;
  }
  if (line == "clear") {
    provision_clear_all();
    printf("cleared\n");
    fflush(stdout);
    return true;
  }
  if (line.rfind("wifi ", 0) == 0) {
    const std::string rest = trim(line.substr(5));
    std::string ssid, pass;
    size_t pos = 0;
    if (!read_wifi_token(rest, pos, ssid)) {
      printf("usage: wifi <ssid> <password>\n");
      fflush(stdout);
      return false;
    }
    const std::string remainder = trim(rest.substr(pos));
    if (remainder.empty()) {
      printf("usage: wifi <ssid> <password>\n");
      fflush(stdout);
      return false;
    }
    if (remainder.front() == '"') {
      size_t pass_pos = 0;
      if (!read_wifi_token(remainder, pass_pos, pass) || !trim(remainder.substr(pass_pos)).empty()) {
        printf("usage: wifi <ssid> <password>\n");
        fflush(stdout);
        return false;
      }
    } else {
      pass = remainder;
    }
    if (ssid.empty() || pass.empty()) {
      printf("usage: wifi <ssid> <password>\n");
      fflush(stdout);
      return false;
    }
    if (!provision_set_wifi(ssid, pass)) {
      printf("saving wifi failed\n");
      fflush(stdout);
      return false;
    }
    printf("saved wifi %s\n", ssid.c_str());
    fflush(stdout);
    return true;
  }
  if (line.rfind("url ", 0) == 0) {
    std::string url = trim(line.substr(4));
    if (url.empty()) {
      printf("usage: url <paperboy-url>\n");
      fflush(stdout);
      return false;
    }
    if (!provision_set_url(url)) {
      printf("saving url failed\n");
      fflush(stdout);
      return false;
    }
    printf("saved url %s\n", url.c_str());
    fflush(stdout);
    return true;
  }
  printf("unknown command\n");
  print_usage();
  return false;
}

void feed_cli_byte(uint8_t c, bool &changed) {
  if (c == '\r') {
    if (g_line_len > 0) {
      g_line[g_line_len] = 0;
      changed |= handle_line(g_line);
      g_line_len = 0;
    }
    g_cr_pending = true;
    return;
  }
  if (c == '\n') {
    if (g_cr_pending) {
      g_cr_pending = false;
      return;
    }
    if (g_line_len > 0) {
      g_line[g_line_len] = 0;
      changed |= handle_line(g_line);
      g_line_len = 0;
    }
    return;
  }
  g_cr_pending = false;
  if (g_line_len + 1 < sizeof(g_line)) {
    g_line[g_line_len++] = static_cast<char>(c);
  }
}

}  // namespace

void provision_init() {
  Provision loaded;
  nvs_read("wifi_ssid", loaded.wifi_ssid);
  nvs_read("wifi_pass", loaded.wifi_pass);
  nvs_read("url", loaded.url);
  nvs_read("key", loaded.key);
  nvs_read("web_code", loaded.web_code);
  if (loaded.web_code.empty()) {
    // The device web UI writes need a persistent local credential (ADR 0254).
    loaded.web_code = make_web_code();
    if (!nvs_write("web_code", loaded.web_code)) {
      ESP_LOGW(TAG, "saving web_code failed");
    }
  }
  {
    std::lock_guard<std::mutex> lock(g_prov_lock);
    g_prov = loaded;
  }
  g_config_changed.store(false);

  if (!g_uart_ready) {
    esp_err_t err = uart_driver_install(UART_NUM_0, 1024, 0, 0, nullptr, 0);
    if (err == ESP_OK || err == ESP_ERR_INVALID_STATE) {
      g_uart_ready = true;
    } else {
      ESP_LOGW(TAG, "UART0 driver install failed: %s", esp_err_to_name(err));
    }
  }
  improv_init();
  ESP_LOGI(TAG, "provisioning on UART0 (serial CLI and Improv) and the captive portal");
}

Provision provision_get() {
  std::lock_guard<std::mutex> lock(g_prov_lock);
  return g_prov;
}

bool provision_set_wifi(const std::string &ssid, const std::string &password, bool notify) {
  g_last_activity_ms.store(pb_millis());
  if (ssid.size() > PB_WIFI_SSID_MAX || password.size() > PB_WIFI_PASSWORD_MAX) {
    ESP_LOGW(TAG, "saving wifi failed: credentials exceed %u byte SSID or %u character password",
             static_cast<unsigned>(PB_WIFI_SSID_MAX), static_cast<unsigned>(PB_WIFI_PASSWORD_MAX));
    return false;
  }
  {
    std::lock_guard<std::mutex> lock(g_prov_lock);
    const bool ssid_saved = nvs_write("wifi_ssid", ssid);
    const bool pass_saved = nvs_write("wifi_pass", password);
    if (!ssid_saved || !pass_saved) {
      return false;
    }
    const bool changed = g_prov.wifi_ssid != ssid || g_prov.wifi_pass != password;
    g_prov.wifi_ssid = ssid;
    g_prov.wifi_pass = password;
    if (changed) {
      pb_wifi_cache_clear();
    }
  }
  if (notify) {
    provision_notify_changed();
  }
  return true;
}

bool provision_clear_wifi(bool notify) { return provision_set_wifi("", "", notify); }

bool provision_set_url(const std::string &url, bool notify) {
  g_last_activity_ms.store(pb_millis());
  {
    std::lock_guard<std::mutex> lock(g_prov_lock);
    const bool url_changed = pb_web_url_changed(g_prov.url.c_str(), url.c_str());
    if (url_changed && !g_prov.key.empty()) {
      // A key belongs to the Paperboy that issued it (ADR 0254). Drop it before
      // the new URL can send it to another host; registration gets it back.
      if (!nvs_write("key", "")) {
        return false;
      }
      g_prov.key.clear();
    }
    if (!nvs_write("url", url)) {
      return false;
    }
    g_prov.url = url;
  }
  if (notify) {
    provision_notify_changed();
  }
  return true;
}

void provision_notify_changed() { g_config_changed.store(true); }

bool provision_poll() {
  if (!g_uart_ready) {
    return false;
  }
  bool changed = false;
  bool read_any = false;
  uint8_t c = 0;
  while (uart_read_bytes(UART_NUM_0, &c, 1, 0) == 1) {
    read_any = true;
    std::string cli_out;
    bool improvised = false;
    const bool consumed = improv_feed_byte(c, g_line_len == 0, cli_out, improvised);
    changed |= improvised;
    if (consumed) {
      if (cli_out.empty()) {
        g_cr_pending = false;
      }
      for (unsigned char ch : cli_out) {
        feed_cli_byte(ch, changed);
      }
    } else {
      feed_cli_byte(c, changed);
    }
  }
  if (read_any) {
    g_last_activity_ms.store(pb_millis());
  }
  if (g_config_changed.exchange(false)) {
    changed = true;
  }
  return changed;
}

uint32_t provision_last_activity_ms() { return g_last_activity_ms.load(); }

bool provision_set_key(const std::string &key) {
  {
    std::lock_guard<std::mutex> lock(g_prov_lock);
    g_prov.key = key;
  }
  return nvs_write("key", key);
}

void provision_clear_key() {
  {
    std::lock_guard<std::mutex> lock(g_prov_lock);
    g_prov.key.clear();
  }
  nvs_write("key", "");
}

void provision_clear_all() {
  bool had_wifi = false;
  {
    std::lock_guard<std::mutex> lock(g_prov_lock);
    had_wifi = !g_prov.wifi_ssid.empty() || !g_prov.wifi_pass.empty();
    g_prov.wifi_ssid.clear();
    g_prov.wifi_pass.clear();
    g_prov.url.clear();
    g_prov.key.clear();
  }
  if (had_wifi) {
    pb_wifi_cache_clear();
  }
  nvs_write("wifi_ssid", "");
  nvs_write("wifi_pass", "");
  nvs_write("url", "");
  nvs_write("key", "");
  g_config_changed.store(true);
}

bool provision_factory_reset(bool notify) {
  g_last_activity_ms.store(pb_millis());
  nvs_handle_t handle;
  esp_err_t err = nvs_open(NVS_NAMESPACE, NVS_READWRITE, &handle);
  if (err != ESP_OK) {
    ESP_LOGW(TAG, "nvs_open failed: %s", esp_err_to_name(err));
    return false;
  }
  err = nvs_erase_all(handle);
  if (err == ESP_OK) {
    err = nvs_commit(handle);
  }
  nvs_close(handle);
  if (err != ESP_OK) {
    ESP_LOGW(TAG, "factory reset failed: %s", esp_err_to_name(err));
    return false;
  }
  bool had_wifi = false;
  {
    std::lock_guard<std::mutex> lock(g_prov_lock);
    had_wifi = !g_prov.wifi_ssid.empty() || !g_prov.wifi_pass.empty();
    g_prov = Provision();
  }
  if (had_wifi) {
    pb_wifi_cache_clear();
  }
  if (notify) {
    provision_notify_changed();
  }
  return true;
}
