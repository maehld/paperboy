#include "web.h"

#include <atomic>
#include <cmath>
#include <cstdio>
#include <cstring>
#include <string>
#include <vector>

#include <esp_http_server.h>
#include <esp_log.h>

#include "board.h"
#include "captive.h"
#include "net.h"
#include "proto.h"
#include "provision.h"
#include "sensors.h"
#include "version.h"

namespace {

constexpr const char *TAG = "web";
constexpr size_t MAX_FORM = 1024;
constexpr uint32_t HTTP_BODY_TIMEOUT_MS = 5000U;
constexpr size_t MAX_URL_LEN = 200;

httpd_handle_t g_server = nullptr;
std::atomic<uint32_t> g_last_activity_ms {0};

void note_http_activity() { g_last_activity_ms.store(pb_millis()); }

std::string html_escape(const std::string &in) {
  std::string out;
  out.reserve(in.size() + 16);
  for (char c : in) {
    switch (c) {
      case '&':
        out += "&amp;";
        break;
      case '<':
        out += "&lt;";
        break;
      case '>':
        out += "&gt;";
        break;
      case '"':
        out += "&quot;";
        break;
      case '\'':
        out += "&#39;";
        break;
      default:
        out += c;
        break;
    }
  }
  return out;
}

int hex_value(char c) {
  if (c >= '0' && c <= '9') {
    return c - '0';
  }
  if (c >= 'a' && c <= 'f') {
    return c - 'a' + 10;
  }
  if (c >= 'A' && c <= 'F') {
    return c - 'A' + 10;
  }
  return -1;
}

std::string url_decode(const std::string &in) {
  std::string out;
  out.reserve(in.size());
  for (size_t i = 0; i < in.size(); i++) {
    const char c = in[i];
    if (c == '+') {
      out += ' ';
    } else if (c == '%' && i + 2 < in.size()) {
      const int hi = hex_value(in[i + 1]);
      const int lo = hex_value(in[i + 2]);
      if (hi >= 0 && lo >= 0) {
        out += static_cast<char>((hi << 4) | lo);
        i += 2;
      } else {
        out += c;
      }
    } else {
      out += c;
    }
  }
  return out;
}

bool form_field(const std::string &body, const std::string &key, std::string &out) {
  out.clear();
  size_t pos = 0;
  while (pos <= body.size()) {
    size_t amp = body.find('&', pos);
    if (amp == std::string::npos) {
      amp = body.size();
    }
    const std::string pair = body.substr(pos, amp - pos);
    const size_t eq = pair.find('=');
    const std::string name = url_decode(eq == std::string::npos ? pair : pair.substr(0, eq));
    if (name == key) {
      out = url_decode(eq == std::string::npos ? std::string() : pair.substr(eq + 1));
      return true;
    }
    pos = amp + 1;
  }
  return false;
}

std::string trim_copy(const std::string &s) {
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

bool get_request_header(httpd_req_t *req, const char *name, std::string &out) {
  out.clear();
  const size_t len = httpd_req_get_hdr_value_len(req, name);
  if (len == 0 || len > 255) {
    return false;
  }
  char buf[256] = {};
  if (httpd_req_get_hdr_value_str(req, name, buf, len + 1) != ESP_OK) {
    return false;
  }
  out.assign(buf, len);
  return true;
}

std::string normalize_authority(const std::string &value) {
  std::string out = trim_copy(value);
  for (char &c : out) {
    if (c >= 'A' && c <= 'Z') {
      c = static_cast<char>(c - 'A' + 'a');
    }
  }
  if (out.size() > 3 && out.compare(out.size() - 3, 3, ":80") == 0) {
    out.resize(out.size() - 3);
  }
  return out;
}

std::string authority_from_url(const std::string &url) {
  size_t start = 0;
  const size_t scheme = url.find("://");
  if (scheme != std::string::npos) {
    start = scheme + 3;
  }
  const size_t end = url.find_first_of("/?#", start);
  std::string authority = url.substr(start, end == std::string::npos ? std::string::npos : end - start);
  const size_t at = authority.rfind('@');
  if (at != std::string::npos) {
    authority = authority.substr(at + 1);
  }
  return normalize_authority(authority);
}

bool same_origin_request(httpd_req_t *req) {
  std::string host;
  if (!get_request_header(req, "Host", host)) {
    return false;
  }
  const std::string target = normalize_authority(host);
  std::string origin;
  if (get_request_header(req, "Origin", origin)) {
    if (origin == "null") {
      return false;
    }
    return authority_from_url(origin) == target;
  }
  std::string referer;
  if (get_request_header(req, "Referer", referer)) {
    return authority_from_url(referer) == target;
  }
  return true;
}

bool valid_paperboy_url(const std::string &raw, std::string &out) {
  out = trim_copy(raw);
  if (out.empty() || out.size() > MAX_URL_LEN) {
    return false;
  }
  size_t host_start = 0;
  if (out.rfind("http://", 0) == 0) {
    host_start = 7;
  } else if (out.rfind("https://", 0) == 0) {
    host_start = 8;
  } else {
    return false;
  }
  if (host_start >= out.size()) {
    return false;
  }
  for (char c : out) {
    const unsigned char u = static_cast<unsigned char>(c);
    if (u <= 0x20 || u == 0x7f) {
      return false;
    }
  }
  const char first = out[host_start];
  if (first == '/' || first == '?' || first == '#' || first == ':') {
    return false;
  }
  if (out.find_first_of("?#", host_start) != std::string::npos) {
    return false;
  }
  const size_t host_end = out.find_first_of("/?#", host_start);
  if (host_end == host_start) {
    return false;
  }
  return true;
}

enum class BodyResult { Ok, TooLarge, Timeout, BadRequest };

BodyResult read_form_body(httpd_req_t *req, std::string &body) {
  body.clear();
  if (req->content_len == 0) {
    return BodyResult::Ok;
  }
  if (req->content_len > MAX_FORM) {
    return BodyResult::TooLarge;
  }
  char buf[MAX_FORM + 1] = {};
  size_t received = 0;
  const uint32_t start = pb_millis();
  while (received < req->content_len) {
    if (pb_millis() - start >= HTTP_BODY_TIMEOUT_MS) {
      return BodyResult::Timeout;
    }
    const int n = httpd_req_recv(req, buf + received, req->content_len - received);
    if (n == HTTPD_SOCK_ERR_TIMEOUT) {
      continue;
    }
    if (n <= 0) {
      return BodyResult::BadRequest;
    }
    received += static_cast<size_t>(n);
  }
  body.assign(buf, received);
  return BodyResult::Ok;
}

esp_err_t send_body_error(httpd_req_t *req, BodyResult result) {
  if (result == BodyResult::TooLarge) {
    httpd_resp_set_status(req, "413 Payload Too Large");
    return httpd_resp_send(req, "Form too large", HTTPD_RESP_USE_STRLEN);
  }
  if (result == BodyResult::Timeout) {
    httpd_resp_set_status(req, "408 Request Timeout");
    return httpd_resp_send(req, "Request timeout", HTTPD_RESP_USE_STRLEN);
  }
  httpd_resp_set_status(req, "400 Bad Request");
  return httpd_resp_send(req, "Bad request", HTTPD_RESP_USE_STRLEN);
}

std::string page_head(const char *title) {
  std::string html = "<!doctype html><html><head><meta charset=\"utf-8\">"
                     "<meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">"
                     "<title>";
  html += title;
  html += "</title><style>"
          "body{font-family:sans-serif;margin:1.5rem;max-width:46rem;line-height:1.4}"
          "h1{font-size:1.5rem}h2{font-size:1.15rem;margin-top:1.5rem}"
          "label{display:block;margin:.6rem 0}input{width:100%;max-width:28rem;padding:.5rem;font-size:1rem}"
          "button{padding:.5rem 1rem;font-size:1rem}"
          "table{border-collapse:collapse;width:100%;max-width:40rem}"
          "th,td{text-align:left;padding:.25rem .5rem;border-bottom:1px solid #ccc;vertical-align:top}"
          "th{width:11rem}pre{white-space:pre-wrap;word-break:break-word;background:#f4f4f4;padding:.6rem}"
          "</style></head><body>";
  return html;
}

esp_err_t send_save_failure(httpd_req_t *req, const std::string &message) {
  const std::string html =
      page_head("Save failed") + "<h1>Save failed</h1><p>" + html_escape(message) + "</p></body></html>";
  httpd_resp_set_status(req, "500 Internal Server Error");
  httpd_resp_set_type(req, "text/html; charset=utf-8");
  return httpd_resp_send(req, html.c_str(), html.size());
}

std::string url_form_html(const std::string &current_url) {
  std::string html = "<h2>Paperboy URL</h2>"
                     "<form method=\"post\" action=\"/url\">"
                     "<label>Paperboy base URL"
                     "<input name=\"url\" type=\"text\" maxlength=\"200\" value=\"" +
                     html_escape(current_url) +
                     "\" placeholder=\"http://10.1.1.2:8090\"></label>"
                     "<button type=\"submit\">Save Paperboy URL</button></form>";
  return html;
}

std::string portal_page() {
  const Provision prov = provision_get();
  std::string html = page_head("Paperboy setup");
  html += "<h1>Paperboy setup</h1>";
  html += "<p>Device " + html_escape(captive_ssid()) + " (" + html_escape(pb_mac_pretty()) + ")</p>";
  html += "<form method=\"post\" action=\"/save\">"
          "<label>Wi-Fi network<input name=\"ssid\" list=\"networks\" maxlength=\"32\" required></label>";
  const std::vector<NetScanEntry> networks = net_scan_wifi();
  if (!networks.empty()) {
    html += "<datalist id=\"networks\">";
    for (const auto &entry : networks) {
      html += "<option value=\"" + html_escape(entry.ssid) + "\">";
      if (entry.auth) {
        html += " (secured)";
      }
      html += "</option>";
    }
    html += "</datalist>";
  }
  html += "<label>Password<input type=\"password\" name=\"password\" maxlength=\"64\"></label>"
          "<button type=\"submit\">Save and connect</button></form>";
  html += url_form_html(prov.url);
  if (!prov.url.empty()) {
    html += "<p>Current URL: " + html_escape(prov.url) + "</p>";
  }
  html += "</body></html>";
  return html;
}

std::string battery_text(const PbBattery &b) {
  std::string text;
  char buf[64];
  if (b.has_volts) {
    std::snprintf(buf, sizeof(buf), "%.2f V", static_cast<double>(b.volts));
    text += buf;
  }
  if (b.has_percent) {
    if (!text.empty()) text += ", ";
    std::snprintf(buf, sizeof(buf), "%.0f %%", static_cast<double>(b.percent));
    text += buf;
  }
  if (b.has_mah) {
    if (!text.empty()) text += ", ";
    std::snprintf(buf, sizeof(buf), "%.1f mAh", static_cast<double>(b.mah));
    text += buf;
  }
  if (b.has_ma) {
    if (!text.empty()) text += ", ";
    std::snprintf(buf, sizeof(buf), "%.1f mA", static_cast<double>(b.ma));
    text += buf;
  }
  if (b.charging >= 0) {
    if (!text.empty()) text += ", ";
    text += b.charging ? "charging" : "not charging";
  }
  return text.empty() ? "not available" : text;
}

std::string diagnostics_html() {
  const Provision prov = provision_get();
  const bool connected = net_connected();
  std::string ip = "not connected";
  if (connected) {
    ip = net_ip();
    if (ip.empty()) ip = "not connected";
  } else if (captive_active()) {
    ip = net_portal_ip() + " (setup hotspot)";
  }
  const PbBattery battery = sensors_read_battery();
  float temperature = NAN;
  float humidity = NAN;
  const bool room_ok = sensors_read_sht40(temperature, humidity);

  std::string html = "<h2>Diagnostics</h2><table>";
  auto row = [&html](const char *name, const std::string &value) {
    html += "<tr><th>" + html_escape(name) + "</th><td>" + html_escape(value) + "</td></tr>";
  };
  row("Firmware", PAPERBOY_FW_VERSION);
  row("Hardware", std::string(PAPERBOY_HARDWARE) + " (" + std::to_string(BOARD_WIDTH) + " x " +
                      std::to_string(BOARD_HEIGHT) + ")");
  row("MAC", pb_mac_pretty());
  row("IP", ip);
  row("Wi-Fi SSID", prov.wifi_ssid.empty() ? "(not configured)" : prov.wifi_ssid);
  if (connected) {
    row("Wi-Fi RSSI", std::to_string(net_rssi()) + " dBm");
  } else {
    row("Wi-Fi RSSI", "not connected");
  }
  row("Battery", battery_text(battery));
  if (room_ok) {
    char buf[64];
    std::snprintf(buf, sizeof(buf), "%.1f C, %.0f %%", static_cast<double>(temperature),
                  static_cast<double>(humidity));
    row("Temperature / humidity", buf);
  } else {
    row("Temperature / humidity", "not available");
  }
  const std::string pair_code = pb_pair_code();
  if (!pair_code.empty()) {
    row("Pairing code", pair_code);
  }
  row("Boot reason", pb_reset_reason());
  html += "</table>";

  html += "<h2>Log ring</h2><pre>";
  const std::vector<PbLogEntry> entries = pb_log_entries();
  if (entries.empty()) {
    html += "(empty)";
  } else {
    for (const auto &entry : entries) {
      const char *level = entry.level == PB_LOG_WARN ? "warn" : (entry.level == PB_LOG_ERROR ? "error" : "info");
      std::string time_text = entry.time == 0 ? std::string("-") : std::to_string(entry.time);
      html += "#" + std::to_string(entry.id) + " " + time_text + " " + level + " " +
              html_escape(entry.message) + "\n";
    }
  }
  html += "</pre>";
  return html;
}

std::string device_page() {
  const Provision prov = provision_get();
  std::string html = page_head("Paperboy device");
  html += "<h1>Paperboy device</h1>";
  html += "<p>MAC " + html_escape(pb_mac_pretty()) + "</p>";
  html += url_form_html(prov.url);
  html += "<h2>Wi-Fi</h2><p>Configured network: ";
  html += prov.wifi_ssid.empty() ? std::string("(not configured)") : html_escape(prov.wifi_ssid);
  html += "</p><form method=\"post\" action=\"/wifi/forget\">"
          "<button type=\"submit\">Forget Wi-Fi and open setup</button></form>";
  html += "<p>Forgetting Wi-Fi clears the credentials and opens the setup hotspot.</p>";
  html += diagnostics_html();
  html += "</body></html>";
  return html;
}

esp_err_t root_handler(httpd_req_t *req) {
  note_http_activity();
  const std::string html = captive_active() ? portal_page() : device_page();
  httpd_resp_set_type(req, "text/html; charset=utf-8");
  httpd_resp_set_hdr(req, "Cache-Control", "no-store");
  return httpd_resp_send(req, html.c_str(), html.size());
}

esp_err_t save_wifi_handler(httpd_req_t *req) {
  note_http_activity();
  if (!same_origin_request(req)) {
    httpd_resp_set_status(req, "403 Forbidden");
    return httpd_resp_send(req, "Cross-origin request rejected", HTTPD_RESP_USE_STRLEN);
  }
  if (!captive_active()) {
    httpd_resp_set_status(req, "404 Not Found");
    return httpd_resp_send(req, "Not found", HTTPD_RESP_USE_STRLEN);
  }
  std::string body;
  const BodyResult body_result = read_form_body(req, body);
  if (body_result != BodyResult::Ok) {
    return send_body_error(req, body_result);
  }
  std::string ssid;
  std::string password;
  if (!form_field(body, "ssid", ssid) || !form_field(body, "password", password) || ssid.empty() ||
      ssid.size() > 32 || password.size() > 64) {
    httpd_resp_set_status(req, "400 Bad Request");
    return httpd_resp_send(req, "SSID or password is invalid", HTTPD_RESP_USE_STRLEN);
  }
  if (!provision_set_wifi(ssid, password, false)) {
    return send_save_failure(req, "Could not save Wi-Fi settings to NVS.");
  }
  const std::string html =
      "<!doctype html><html><head><meta charset=\"utf-8\">"
      "<meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">"
      "<title>Paperboy setup</title></head><body><h1>Saved</h1>"
      "<p>Paperboy connects to " +
      html_escape(ssid) + " and retries the device setup.</p></body></html>";
  httpd_resp_set_type(req, "text/html; charset=utf-8");
  const esp_err_t err = httpd_resp_send(req, html.c_str(), html.size());
  ESP_LOGI(TAG, "captive portal saved Wi-Fi %s", ssid.c_str());
  provision_notify_changed();
  return err;
}

esp_err_t save_url_handler(httpd_req_t *req) {
  note_http_activity();
  if (!same_origin_request(req)) {
    httpd_resp_set_status(req, "403 Forbidden");
    return httpd_resp_send(req, "Cross-origin request rejected", HTTPD_RESP_USE_STRLEN);
  }
  std::string body;
  const BodyResult body_result = read_form_body(req, body);
  if (body_result != BodyResult::Ok) {
    return send_body_error(req, body_result);
  }
  std::string raw_url;
  std::string url;
  if (!form_field(body, "url", raw_url) || !valid_paperboy_url(raw_url, url)) {
    const std::string html = std::string("<!doctype html><html><head><meta charset=\"utf-8\"><title>Invalid URL</title>"
                                         "</head><body><h1>Invalid Paperboy URL</h1>"
                                         "<p>Enter an http:// or https:// URL without spaces, query or fragment.</p></body></html>");
    httpd_resp_set_status(req, "400 Bad Request");
    httpd_resp_set_type(req, "text/html; charset=utf-8");
    return httpd_resp_send(req, html.c_str(), html.size());
  }
  if (!provision_set_url(url, false)) {
    return send_save_failure(req, "Could not save the Paperboy URL to NVS.");
  }
  httpd_resp_set_status(req, "303 See Other");
  httpd_resp_set_hdr(req, "Location", "/");
  const esp_err_t err = httpd_resp_send(req, nullptr, 0);
  ESP_LOGI(TAG, "device web UI saved Paperboy URL %s", url.c_str());
  provision_notify_changed();
  return err;
}

esp_err_t forget_wifi_handler(httpd_req_t *req) {
  note_http_activity();
  if (!same_origin_request(req)) {
    httpd_resp_set_status(req, "403 Forbidden");
    return httpd_resp_send(req, "Cross-origin request rejected", HTTPD_RESP_USE_STRLEN);
  }
  if (!provision_clear_wifi(false)) {
    return send_save_failure(req, "Could not clear Wi-Fi settings in NVS.");
  }
  const std::string html =
      "<!doctype html><html><head><meta charset=\"utf-8\">"
      "<meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">"
      "<title>Wi-Fi forgotten</title></head><body><h1>Wi-Fi forgotten</h1>"
      "<p>Join the setup hotspot " +
      html_escape(captive_ssid()) + " and open <a href=\"http://" + html_escape(net_portal_ip()) + "/\">http://" +
      html_escape(net_portal_ip()) + "/</a>.</p></body></html>";
  httpd_resp_set_type(req, "text/html; charset=utf-8");
  const esp_err_t err = httpd_resp_send(req, html.c_str(), html.size());
  ESP_LOGI(TAG, "device web UI cleared Wi-Fi settings");
  net_disconnect_station();
  provision_notify_changed();
  return err;
}

esp_err_t redirect_handler(httpd_req_t *req) {
  note_http_activity();
  if (captive_active()) {
    const std::string location = "http://" + net_portal_ip() + "/";
    httpd_resp_set_status(req, "302 Found");
    httpd_resp_set_hdr(req, "Location", location.c_str());
    return httpd_resp_send(req, nullptr, 0);
  }
  httpd_resp_set_status(req, "404 Not Found");
  return httpd_resp_send(req, "Not found", HTTPD_RESP_USE_STRLEN);
}

}  // namespace

void web_start() {
  if (g_server != nullptr) {
    return;
  }
  httpd_config_t config = HTTPD_DEFAULT_CONFIG();
  config.server_port = 80;
  config.stack_size = 10240;
  config.lru_purge_enable = true;
  config.max_uri_handlers = 10;
  config.uri_match_fn = httpd_uri_match_wildcard;
  if (httpd_start(&g_server, &config) != ESP_OK) {
    ESP_LOGW(TAG, "device web server start failed");
    g_server = nullptr;
    return;
  }
  const httpd_uri_t root_uri = {"/", HTTP_GET, root_handler, nullptr};
  const httpd_uri_t portal_save_uri = {"/save", HTTP_POST, save_wifi_handler, nullptr};
  const httpd_uri_t url_save_uri = {"/url", HTTP_POST, save_url_handler, nullptr};
  const httpd_uri_t forget_uri = {"/wifi/forget", HTTP_POST, forget_wifi_handler, nullptr};
  const httpd_uri_t redirect_uri = {"/*", HTTP_GET, redirect_handler, nullptr};
  httpd_register_uri_handler(g_server, &root_uri);
  httpd_register_uri_handler(g_server, &portal_save_uri);
  httpd_register_uri_handler(g_server, &url_save_uri);
  httpd_register_uri_handler(g_server, &forget_uri);
  httpd_register_uri_handler(g_server, &redirect_uri);
  ESP_LOGI(TAG, "device web UI on port 80");
}

void web_stop() {
  if (g_server == nullptr) {
    return;
  }
  httpd_stop(g_server);
  g_server = nullptr;
  ESP_LOGI(TAG, "device web UI stopped");
}

uint32_t web_last_activity_ms() { return g_last_activity_ms.load(); }
