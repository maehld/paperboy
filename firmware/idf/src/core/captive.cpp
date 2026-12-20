#include "captive.h"

#include <atomic>
#include <cstdio>
#include <cstring>
#include <string>
#include <vector>

#include <esp_http_server.h>
#include <esp_log.h>
#include <freertos/FreeRTOS.h>
#include <freertos/semphr.h>
#include <freertos/task.h>
#include <lwip/sockets.h>

#include "net.h"
#include "proto.h"
#include "provision.h"

namespace {

constexpr const char *TAG = "captive";
constexpr uint16_t DNS_PORT = 53;
constexpr size_t MAX_FORM = 512;
constexpr uint32_t HTTP_BODY_TIMEOUT_MS = 5000U;

httpd_handle_t g_server = nullptr;
TaskHandle_t g_dns_task = nullptr;
SemaphoreHandle_t g_dns_wake = nullptr;
SemaphoreHandle_t g_dns_done = nullptr;
std::atomic<bool> g_dns_stop {false};
bool g_dns_running = false;
bool g_active = false;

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

std::string portal_page() {
  std::string html =
      "<!doctype html><html><head><meta charset=\"utf-8\">"
      "<meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">"
      "<title>Paperboy setup</title><style>"
      "body{font-family:sans-serif;margin:1.5rem;max-width:28rem}"
      "label{display:block;margin:.8rem 0}input,select{width:100%;padding:.5rem;font-size:1rem}"
      "button{padding:.6rem 1.2rem;font-size:1rem}"
      "</style></head><body><h1>Paperboy setup</h1>";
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
          "<button type=\"submit\">Save and connect</button></form></body></html>";
  return html;
}

esp_err_t root_handler(httpd_req_t *req) {
  const std::string html = portal_page();
  httpd_resp_set_type(req, "text/html; charset=utf-8");
  httpd_resp_set_hdr(req, "Cache-Control", "no-store");
  return httpd_resp_send(req, html.c_str(), html.size());
}

esp_err_t save_handler(httpd_req_t *req) {
  if (req->content_len == 0 || req->content_len > MAX_FORM) {
    httpd_resp_set_status(req, "413 Payload Too Large");
    return httpd_resp_send(req, "Form too large", HTTPD_RESP_USE_STRLEN);
  }
  char buf[MAX_FORM + 1] = {};
  size_t received = 0;
  const uint32_t read_start = pb_millis();
  while (received < req->content_len) {
    if (pb_millis() - read_start >= HTTP_BODY_TIMEOUT_MS) {
      httpd_resp_set_status(req, "408 Request Timeout");
      return httpd_resp_send(req, "Request timeout", HTTPD_RESP_USE_STRLEN);
    }
    const int n = httpd_req_recv(req, buf + received, req->content_len - received);
    if (n == HTTPD_SOCK_ERR_TIMEOUT) {
      continue;
    }
    if (n <= 0) {
      httpd_resp_set_status(req, "400 Bad Request");
      return httpd_resp_send(req, "Bad request", HTTPD_RESP_USE_STRLEN);
    }
    received += static_cast<size_t>(n);
  }
  buf[received] = 0;
  const std::string body(buf, received);
  std::string ssid;
  std::string password;
  if (!form_field(body, "ssid", ssid) || !form_field(body, "password", password) || ssid.empty() ||
      ssid.size() > 32 || password.size() > 64) {
    httpd_resp_set_status(req, "400 Bad Request");
    return httpd_resp_send(req, "SSID or password is invalid", HTTPD_RESP_USE_STRLEN);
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
  provision_set_wifi(ssid, password);
  return err;
}

esp_err_t redirect_handler(httpd_req_t *req) {
  const std::string location = "http://" + net_portal_ip() + "/";
  httpd_resp_set_status(req, "302 Found");
  httpd_resp_set_hdr(req, "Location", location.c_str());
  return httpd_resp_send(req, nullptr, 0);
}

void dns_task(void *) {
  for (;;) {
    if (xSemaphoreTake(g_dns_wake, portMAX_DELAY) != pdTRUE) {
      continue;
    }
    int sock = socket(AF_INET, SOCK_DGRAM, IPPROTO_IP);
    if (sock < 0) {
      ESP_LOGE(TAG, "DNS socket failed");
      xSemaphoreGive(g_dns_done);
      continue;
    }
    int reuse = 1;
    setsockopt(sock, SOL_SOCKET, SO_REUSEADDR, &reuse, sizeof(reuse));
    struct timeval timeout = {};
    timeout.tv_sec = 0;
    timeout.tv_usec = 200000;
    setsockopt(sock, SOL_SOCKET, SO_RCVTIMEO, &timeout, sizeof(timeout));
    sockaddr_in addr = {};
    addr.sin_family = AF_INET;
    addr.sin_port = htons(DNS_PORT);
    addr.sin_addr.s_addr = htonl(INADDR_ANY);
    if (bind(sock, reinterpret_cast<sockaddr *>(&addr), sizeof(addr)) < 0) {
      ESP_LOGW(TAG, "DNS bind port %u failed", static_cast<unsigned>(DNS_PORT));
      close(sock);
      xSemaphoreGive(g_dns_done);
      continue;
    }
    unsigned int ip[4] = {192, 168, 4, 1};
    const std::string ip_text = net_portal_ip();
    unsigned int parsed[4] = {};
    if (std::sscanf(ip_text.c_str(), "%u.%u.%u.%u", &parsed[0], &parsed[1], &parsed[2], &parsed[3]) == 4) {
      for (int i = 0; i < 4; i++) {
        ip[i] = parsed[i] & 0xFFU;
      }
    }

    uint8_t query[512];
    uint8_t response[640];
    while (!g_dns_stop.load()) {
      sockaddr_in from = {};
      socklen_t from_len = sizeof(from);
      const int n = recvfrom(sock, query, sizeof(query), 0, reinterpret_cast<sockaddr *>(&from), &from_len);
      if (n < 12) {
        continue;
      }
      if ((query[2] & 0x80U) != 0 || query[4] != 0 || query[5] != 1) {
        continue;
      }
      size_t off = 12;
      bool valid = false;
      while (off < static_cast<size_t>(n)) {
        const uint8_t label = query[off];
        if (label == 0) {
          off++;
          valid = true;
          break;
        }
        if ((label & 0xC0U) != 0 || off + 1 + label > static_cast<size_t>(n)) {
          break;
        }
        off += 1 + label;
      }
      if (!valid || off + 4 > static_cast<size_t>(n)) {
        continue;
      }
      const uint16_t qtype = static_cast<uint16_t>((query[off] << 8) | query[off + 1]);
      const size_t question_end = off + 4;
      const bool answer = qtype == 1;
      const size_t response_len = question_end + (answer ? 16 : 0);
      if (response_len > sizeof(response)) {
        continue;
      }
      std::memcpy(response, query, question_end);
      response[2] = static_cast<uint8_t>(0x80U | (query[2] & 0x01U));
      response[3] = 0x80;
      response[4] = 0;
      response[5] = 1;
      response[6] = 0;
      response[7] = answer ? 1 : 0;
      response[8] = 0;
      response[9] = 0;
      response[10] = 0;
      response[11] = 0;
      if (answer) {
        uint8_t *a = response + question_end;
        a[0] = 0xC0;
        a[1] = 0x0C;
        a[2] = 0x00;
        a[3] = 0x01;
        a[4] = 0x00;
        a[5] = 0x01;
        a[6] = 0;
        a[7] = 0;
        a[8] = 0;
        a[9] = 60;
        a[10] = 0;
        a[11] = 4;
        a[12] = static_cast<uint8_t>(ip[0]);
        a[13] = static_cast<uint8_t>(ip[1]);
        a[14] = static_cast<uint8_t>(ip[2]);
        a[15] = static_cast<uint8_t>(ip[3]);
      }
      sendto(sock, response, response_len, 0, reinterpret_cast<sockaddr *>(&from), from_len);
    }
    close(sock);
    xSemaphoreGive(g_dns_done);
  }
}

bool start_dns() {
  if (g_dns_wake == nullptr || g_dns_done == nullptr) {
    g_dns_wake = xSemaphoreCreateBinary();
    g_dns_done = xSemaphoreCreateBinary();
    if (g_dns_wake == nullptr || g_dns_done == nullptr) {
      ESP_LOGW(TAG, "DNS semaphores failed");
      return false;
    }
  }
  if (g_dns_task == nullptr) {
    if (xTaskCreate(dns_task, "portal_dns", 4096, nullptr, 4, &g_dns_task) != pdPASS) {
      ESP_LOGW(TAG, "DNS task creation failed");
      g_dns_task = nullptr;
      return false;
    }
  }
  while (xSemaphoreTake(g_dns_done, 0) == pdTRUE) {
  }
  g_dns_stop.store(false);
  g_dns_running = true;
  xSemaphoreGive(g_dns_wake);
  return true;
}

void stop_dns() {
  if (!g_dns_running) {
    return;
  }
  g_dns_stop.store(true);
  if (xSemaphoreTake(g_dns_done, pdMS_TO_TICKS(3000)) != pdTRUE) {
    ESP_LOGW(TAG, "DNS task did not stop in time");
  }
  g_dns_running = false;
}

}  // namespace

std::string captive_ssid() { return std::string("paperboy-") + pb_mac_suffix(); }

bool captive_active() { return g_active; }

void captive_start() {
  if (g_active) {
    return;
  }
  const std::string ssid = captive_ssid();
  if (!net_portal_start(ssid)) {
    ESP_LOGW(TAG, "cannot start provisioning AP");
    return;
  }

  if (!start_dns()) {
    net_portal_stop();
    return;
  }

  httpd_config_t config = HTTPD_DEFAULT_CONFIG();
  config.server_port = 80;
  config.stack_size = 8192;
  config.lru_purge_enable = true;
  config.max_uri_handlers = 8;
  config.uri_match_fn = httpd_uri_match_wildcard;
  if (httpd_start(&g_server, &config) != ESP_OK) {
    ESP_LOGW(TAG, "HTTP portal server start failed");
    g_server = nullptr;
    stop_dns();
    net_portal_stop();
    return;
  }
  const httpd_uri_t root_uri = {"/", HTTP_GET, root_handler, nullptr};
  const httpd_uri_t save_uri = {"/save", HTTP_POST, save_handler, nullptr};
  const httpd_uri_t redirect_uri = {"/*", HTTP_GET, redirect_handler, nullptr};
  httpd_register_uri_handler(g_server, &root_uri);
  httpd_register_uri_handler(g_server, &save_uri);
  httpd_register_uri_handler(g_server, &redirect_uri);
  g_active = true;
  ESP_LOGI(TAG, "captive portal at http://%s/ on %s", net_portal_ip().c_str(), ssid.c_str());
}

void captive_stop() {
  if (!g_active && g_server == nullptr && !g_dns_running) {
    return;
  }
  g_active = false;
  if (g_server != nullptr) {
    httpd_stop(g_server);
    g_server = nullptr;
  }
  stop_dns();
  net_portal_stop();
  ESP_LOGI(TAG, "captive portal stopped");
}
