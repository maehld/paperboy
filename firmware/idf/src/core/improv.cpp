#include "improv.h"

#include <cstring>
#include <string>
#include <vector>

#include <driver/uart.h>
#include <esp_log.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>

#include "board.h"
#include "captive.h"
#include "net.h"
#include "proto.h"
#include "provision.h"
#include "version.h"

namespace {

constexpr const char *TAG = "improv";
constexpr uint8_t VERSION = 1;
constexpr uint8_t TYPE_CURRENT_STATE = 0x01;
constexpr uint8_t TYPE_ERROR_STATE = 0x02;
constexpr uint8_t TYPE_RPC = 0x03;
constexpr uint8_t TYPE_RPC_RESULT = 0x04;

constexpr uint8_t CMD_SEND_WIFI = 0x01;
constexpr uint8_t CMD_GET_CURRENT_STATE = 0x02;
constexpr uint8_t CMD_GET_DEVICE_INFO = 0x03;
constexpr uint8_t CMD_GET_WIFI_NETWORKS = 0x04;

constexpr uint8_t STATE_READY = 0x02;
constexpr uint8_t STATE_PROVISIONING = 0x03;
constexpr uint8_t STATE_PROVISIONED = 0x04;

constexpr uint8_t ERROR_NONE = 0x00;
constexpr uint8_t ERROR_INVALID_RPC = 0x01;
constexpr uint8_t ERROR_UNKNOWN_RPC = 0x02;
constexpr uint8_t ERROR_UNABLE_TO_CONNECT = 0x03;

constexpr size_t MAX_RPC_PAYLOAD = 255;
constexpr char HEADER[] = "IMPROV";
constexpr size_t HEADER_LEN = 6;

uint8_t g_frame[265];
size_t g_frame_len = 0;
bool g_in_frame = false;
uint32_t g_last_byte_ms = 0;

void write_frame(uint8_t type, const uint8_t *data, size_t len) {
  if (len > 255) {
    return;
  }
  uint8_t frame[10 + 255];
  std::memcpy(frame, HEADER, HEADER_LEN);
  frame[6] = VERSION;
  frame[7] = type;
  frame[8] = static_cast<uint8_t>(len);
  if (len > 0 && data != nullptr) {
    std::memcpy(frame + 9, data, len);
  }
  uint32_t sum = 0;
  for (size_t i = 0; i < 9 + len; i++) {
    sum += frame[i];
  }
  frame[9 + len] = static_cast<uint8_t>(sum & 0xFF);
  uart_write_bytes(UART_NUM_0, frame, 10 + len);
  uart_wait_tx_done(UART_NUM_0, pdMS_TO_TICKS(100));
}

void send_current_state(uint8_t state) { write_frame(TYPE_CURRENT_STATE, &state, 1); }
void send_error(uint8_t error) { write_frame(TYPE_ERROR_STATE, &error, 1); }

void send_rpc_result(uint8_t command, const std::string *strings, size_t count) {
  uint8_t data[MAX_RPC_PAYLOAD + 2] = {};
  data[0] = command;
  size_t pos = 2;
  for (size_t i = 0; i < count; i++) {
    const std::string &s = strings[i];
    if (s.size() > 254 || pos + 1 + s.size() > MAX_RPC_PAYLOAD) {
      break;
    }
    data[pos++] = static_cast<uint8_t>(s.size());
    if (!s.empty()) {
      std::memcpy(data + pos, s.data(), s.size());
      pos += s.size();
    }
  }
  data[1] = static_cast<uint8_t>(pos - 2);
  write_frame(TYPE_RPC_RESULT, data, pos);
}

void send_empty_result(uint8_t command) { send_rpc_result(command, nullptr, 0); }

std::string device_name() { return std::string("paperboy-") + pb_mac_suffix(); }

void handle_send_wifi(const uint8_t *payload, size_t len) {
#if PAPERBOY_SELFTEST
  (void) payload;
  (void) len;
  // The selftest environment never starts Wi-Fi or networking.
  send_error(ERROR_UNABLE_TO_CONNECT);
  send_current_state(STATE_READY);
#else
  if (len < 2) {
    send_error(ERROR_INVALID_RPC);
    return;
  }
  const size_t ssid_len = payload[0];
  if (1 + ssid_len >= len) {
    send_error(ERROR_INVALID_RPC);
    return;
  }
  const size_t pass_len = payload[1 + ssid_len];
  if (2 + ssid_len + pass_len != len) {
    send_error(ERROR_INVALID_RPC);
    return;
  }
  if (ssid_len == 0 || ssid_len > 32 || pass_len > 64) {
    send_error(ERROR_INVALID_RPC);
    return;
  }
  std::string ssid(reinterpret_cast<const char *>(payload + 1), ssid_len);
  std::string password(reinterpret_cast<const char *>(payload + 2 + ssid_len), pass_len);
  ESP_LOGI(TAG, "Send Wi-Fi for SSID %s", ssid.c_str());
  send_current_state(STATE_PROVISIONING);
  captive_stop();
  Provision next = provision_get();
  next.wifi_ssid = ssid;
  next.wifi_pass = password;
  if (!net_force_connect(next, 15000)) {
    ESP_LOGW(TAG, "unable to connect to %s", ssid.c_str());
    send_error(ERROR_UNABLE_TO_CONNECT);
    send_current_state(STATE_READY);
    return;
  }
  provision_set_wifi(ssid, password);
  send_current_state(STATE_PROVISIONED);
  send_empty_result(CMD_SEND_WIFI);
#endif
}

void handle_rpc_command(uint8_t command, const uint8_t *payload, size_t len) {
  send_error(ERROR_NONE);
  switch (command) {
    case CMD_SEND_WIFI:
      handle_send_wifi(payload, len);
      break;
    case CMD_GET_CURRENT_STATE: {
      const uint8_t state = net_connected() ? STATE_PROVISIONED : STATE_READY;
      send_current_state(state);
      if (state == STATE_PROVISIONED) {
        send_empty_result(CMD_GET_CURRENT_STATE);
      }
      break;
    }
    case CMD_GET_DEVICE_INFO: {
      const std::string info[] = {
          "Paperboy",
          PAPERBOY_FW_VERSION,
          std::string(PAPERBOY_HARDWARE) + "/esp32-s3",
          device_name(),
      };
      send_rpc_result(CMD_GET_DEVICE_INFO, info, sizeof(info) / sizeof(info[0]));
      break;
    }
    case CMD_GET_WIFI_NETWORKS: {
#if !PAPERBOY_SELFTEST
      const std::vector<NetScanEntry> networks = net_scan_wifi();
      for (const auto &entry : networks) {
        std::string fields[3] = {entry.ssid, std::to_string(entry.rssi), entry.auth ? "YES" : "NO"};
        send_rpc_result(CMD_GET_WIFI_NETWORKS, fields, 3);
      }
#endif
      send_empty_result(CMD_GET_WIFI_NETWORKS);
      break;
    }
    default:
      send_error(ERROR_UNKNOWN_RPC);
      break;
  }
}

void handle_frame(uint8_t type, const uint8_t *data, size_t len) {
  if (type != TYPE_RPC) {
    return;
  }
  if (len < 2 || data[1] != len - 2) {
    send_error(ERROR_INVALID_RPC);
    return;
  }
  const uint8_t command = data[0];
  const uint8_t payload_len = data[1];
  handle_rpc_command(command, data + 2, payload_len);
}

void flush_to_cli(const uint8_t *data, size_t len, std::string &cli_out) {
  if (len > 0) {
    cli_out.append(reinterpret_cast<const char *>(data), len);
  }
}

}  // namespace

void improv_init() {
  g_frame_len = 0;
  g_in_frame = false;
  ESP_LOGI(TAG, "Improv serial on UART0 ready");
}

bool improv_feed_byte(uint8_t byte, bool at_cli_line_start, std::string &cli_out, bool &changed) {
  if (g_in_frame && pb_millis() - g_last_byte_ms > 1000U) {
    g_frame_len = 0;
    g_in_frame = false;
  }
  if (!g_in_frame) {
    if (at_cli_line_start && byte == 'I') {
      g_in_frame = true;
      g_last_byte_ms = pb_millis();
      g_frame_len = 0;
      g_frame[g_frame_len++] = byte;
      return true;
    }
    return false;
  }
  g_last_byte_ms = pb_millis();

  if (g_frame_len >= sizeof(g_frame)) {
    flush_to_cli(g_frame, g_frame_len, cli_out);
    g_frame_len = 0;
    g_in_frame = false;
    return true;
  }
  g_frame[g_frame_len++] = byte;

  // Verify the constant header and version as bytes arrive.
  const size_t pos = g_frame_len - 1;
  if (pos < HEADER_LEN) {
    if (g_frame[pos] != static_cast<uint8_t>(HEADER[pos])) {
      flush_to_cli(g_frame, g_frame_len, cli_out);
      g_frame_len = 0;
      g_in_frame = false;
    }
    return true;
  }
  if (pos == HEADER_LEN && g_frame[pos] != VERSION) {
    flush_to_cli(g_frame, g_frame_len, cli_out);
    g_frame_len = 0;
    g_in_frame = false;
    return true;
  }
  if (g_frame_len < 9) {
    return true;
  }
  const uint8_t type = g_frame[7];
  const uint8_t data_len = g_frame[8];
  const size_t total = 10 + static_cast<size_t>(data_len);
  if (g_frame_len < total) {
    return true;
  }
  uint32_t sum = 0;
  for (size_t i = 0; i + 1 < total; i++) {
    sum += g_frame[i];
  }
  if (static_cast<uint8_t>(sum & 0xFF) != g_frame[total - 1]) {
    if (type == TYPE_RPC) {
      send_error(ERROR_INVALID_RPC);
    }
    g_frame_len = 0;
    g_in_frame = false;
    return true;
  }
  const Provision before = provision_get();
  handle_frame(type, g_frame + 9, data_len);
  const Provision after = provision_get();
  if (before.wifi_ssid != after.wifi_ssid || before.wifi_pass != after.wifi_pass) {
    changed = true;
  }
  g_frame_len = 0;
  g_in_frame = false;
  return true;
}
