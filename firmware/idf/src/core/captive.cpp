// Captive portal support: provisioning SoftAP paperboy-<mac suffix> and DNS
// hijack. The shared HTTP server serves the portal page while g_active is set.
#include "captive.h"

#include <atomic>
#include <cstdio>
#include <cstring>
#include <string>

#include <esp_log.h>
#include <freertos/FreeRTOS.h>
#include <freertos/semphr.h>
#include <freertos/task.h>
#include <lwip/sockets.h>

#include "net.h"
#include "proto.h"

namespace {

constexpr const char *TAG = "captive";
constexpr uint16_t DNS_PORT = 53;

TaskHandle_t g_dns_task = nullptr;
SemaphoreHandle_t g_dns_wake = nullptr;
SemaphoreHandle_t g_dns_done = nullptr;
std::atomic<bool> g_dns_stop {false};
bool g_dns_running = false;
std::atomic<bool> g_active {false};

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

bool captive_active() { return g_active.load(); }

void captive_start() {
  if (g_active.load()) {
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
  g_active.store(true);
  ESP_LOGI(TAG, "captive portal AP started: %s at %s", ssid.c_str(), net_portal_ip().c_str());
}

void captive_stop() {
  if (!g_active.load() && !g_dns_running) {
    return;
  }
  g_active.store(false);
  stop_dns();
  net_portal_stop();
  ESP_LOGI(TAG, "captive portal stopped");
}
