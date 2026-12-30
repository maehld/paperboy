// Paperboy wake cycle: provisioning, registration, sync, image download,
// paint, input and sleep. Board details stay behind board.h and display.h.
#include <algorithm>
#include <atomic>
#include <cmath>
#include <cstdio>
#include <cstring>
#include <string>

#include <esp_heap_caps.h>
#include <esp_log.h>
#include <esp_system.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>

#include "board.h"
#include "captive.h"
#include "cycle.h"
#include "display.h"
#include "motion_wake.h"
#include "net.h"
#include "ota.h"
#include "proto.h"
#include "provision.h"
#include "sensors.h"
#include "text.h"
#include "touch.h"
#include "touch_wake.h"
#include "version.h"
#include "web.h"

namespace {

constexpr const char *TAG = "paperboy";
constexpr size_t DOWNLOAD_BUF_SIZE = BOARD_DOWNLOAD_BUF_SIZE;
constexpr bool PARTIAL_SUPPORTED = BOARD_PARTIAL_SUPPORTED;
constexpr uint32_t SETUP_FAST_WINDOW_MS = 15U * 60U * 1000U;
constexpr uint32_t SETUP_RETRY_INTERVAL_MS = 15U * 1000U;
constexpr uint32_t SETUP_SLOW_SLEEP_S = 300U;
constexpr uint32_t SETUP_SLOW_WINDOW_MS = 60U * 1000U;
constexpr uint32_t POWER_ON_AWAKE_MS = 180U * 1000U;
constexpr uint32_t LOCAL_INPUT_IDLE_MS = 120U * 1000U;

enum class SetupDetailKind {
  None,
  Pairing,
  Unknown,
  Server,
};

struct SetupDetail {
  SetupDetailKind kind = SetupDetailKind::None;
  std::string code;
  int status = 0;

  bool empty() const { return kind == SetupDetailKind::None; }
  void clear() {
    kind = SetupDetailKind::None;
    code.clear();
    status = 0;
  }
};

SetupDetail pairing_detail(const std::string &code) {
  SetupDetail detail;
  detail.kind = SetupDetailKind::Pairing;
  detail.code = code;
  return detail;
}

SetupDetail unknown_detail() {
  SetupDetail detail;
  detail.kind = SetupDetailKind::Unknown;
  return detail;
}

SetupDetail server_detail(int status) {
  SetupDetail detail;
  detail.kind = SetupDetailKind::Server;
  detail.status = status;
  return detail;
}

// State of the current wake / cycle.
std::string g_wake_reason = "powercycle";
int g_listen_s = 0;
bool g_manual_sleep = false;
bool g_panel_settings_changed = false;
bool g_stay_awake = false;
bool g_beep_pending = false;
bool g_blink_pending = false;
std::string g_image_path;
std::string g_image_hash;
bool g_overlay_mode = false;
PbPatch g_patches[PB_MAX_PATCHES];
int g_patch_count = 0;
// True while the local persistent overlay/page framebuffer holds the image
// named by the shown hash since this boot (ADR 0229). Sticky keeps a mono
// overlay buffer; E1003 keeps its gray16 page buffer. It resets on every wake
// and when a paint fails or a status screen replaces the shown page.
bool g_buffer_valid = false;
std::string g_fw_version_offer;
std::string g_fw_path;
std::string g_fw_md5;
PbOtaManifest g_fw_manifest;
SetupDetail g_setup_detail;
uint8_t *g_download_buf = nullptr;
std::atomic<bool> g_input_enabled {false};
std::atomic<bool> g_pending_button {false};
std::atomic<bool> g_pending_touch {false};
[[maybe_unused]] TaskHandle_t g_input_task = nullptr;
#if !PAPERBOY_SELFTEST && !BOARD_TEXT_DISPLAY
// Early Wi-Fi reconnect that overlaps the panel initialisation. The task only
// runs when provisioning is complete and the main task joins it before the
// sync loop.
Provision g_preconnect_prov;
std::atomic<bool> g_preconnect_done {false};
bool g_preconnect_started = false;
#endif
uint32_t g_setup_fast_start = 0;
uint32_t g_power_on_deadline_ms = 0;
uint32_t g_last_local_activity_ms = 0;
uint32_t g_seen_provision_activity_ms = 0;
uint32_t g_seen_web_activity_ms = 0;

enum class CycleOutcome {
  Done,
  Resync,
  SleepNow,
  NeedSetup,
};

enum class WaitOutcome {
  Resync,
  Timer,
  Restart,
  Timeout,
  Sleep,
};

enum class SetupWait {
  Done,
  Changed,
  Timeout,
};

std::string pb_base(const std::string &url) {
  std::string s = url;
  while (!s.empty() && (s.back() == '/' || s.back() == ' ')) {
    s.pop_back();
  }
  return s;
}

void note_local_activity_at(uint32_t timestamp) {
  if (timestamp == 0) {
    return;
  }
  if (g_last_local_activity_ms == 0 ||
      static_cast<int32_t>(timestamp - g_last_local_activity_ms) > 0) {
    g_last_local_activity_ms = timestamp;
  }
}

void note_local_activity() { note_local_activity_at(pb_millis()); }

void poll_provision_activity() {
  const uint32_t timestamp = provision_last_activity_ms();
  if (timestamp != g_seen_provision_activity_ms) {
    g_seen_provision_activity_ms = timestamp;
    note_local_activity_at(timestamp);
  }
}

void poll_web_activity() {
  const uint32_t timestamp = web_last_activity_ms();
  if (timestamp != g_seen_web_activity_ms) {
    g_seen_web_activity_ms = timestamp;
    note_local_activity_at(timestamp);
  }
}

[[noreturn]] void restart_device(bool factory_reset) {
  web_stop();
  if (factory_reset) {
    if (!provision_factory_reset(false)) {
      ESP_LOGW(TAG, "factory reset could not clear NVS");
    }
    pb_clear_rtc_state();
  }
  display_sleep();
  fflush(stdout);
  vTaskDelay(pdMS_TO_TICKS(100));
  esp_restart();
}

void poll_web_actions() {
  if (web_take_signal_request()) {
    ESP_LOGI(TAG, "signal requested from device web UI");
    board_beep();
    board_blink();
  }
  if (web_take_reset_request()) {
    ESP_LOGI(TAG, "factory reset requested from device web UI");
    restart_device(true);
  }
  if (web_take_restart_request()) {
    ESP_LOGI(TAG, "restart requested from device web UI");
    restart_device(false);
  }
  if (web_take_sleep_request()) {
    g_manual_sleep = true;
    ESP_LOGI(TAG, "deep sleep requested from device web UI");
  }
#if BOARD_TEXT_DISPLAY
  if (display_pending_text_panel_settings()) {
    if (display_apply_text_panel_settings()) {
      ESP_LOGI(TAG, "display I2C settings applied and panel redrawn");
    } else {
      ESP_LOGW(TAG, "display did not answer on the new I2C settings");
    }
  }
#endif
}

bool poll_provision() {
  const bool changed = provision_poll();
  poll_provision_activity();
  if (changed) {
    note_local_activity();
  }
  return changed;
}

bool activity_deadline_ms(uint32_t &deadline) {
  if (g_last_local_activity_ms == 0) {
    return false;
  }
  deadline = g_last_local_activity_ms + LOCAL_INPUT_IDLE_MS;
  return static_cast<int32_t>(deadline - pb_millis()) > 0;
}

void start_setup_reason(const std::string &reason) {
  if (pb_setup_reason() != reason) {
    pb_set_setup_reason(reason);
    pb_set_setup_slow(false);
    g_setup_fast_start = pb_millis();
  } else if (!pb_setup_slow() && g_setup_fast_start == 0) {
    g_setup_fast_start = pb_millis();
  }
}

uint32_t setup_deadline_ms() {
  if (g_setup_fast_start == 0) {
    g_setup_fast_start = pb_millis();
  }
  return g_setup_fast_start + SETUP_FAST_WINDOW_MS;
}

bool setup_fast_expired() {
  if (pb_setup_slow()) {
    return true;
  }
  const uint32_t deadline = setup_deadline_ms();
  return static_cast<int32_t>(pb_millis() - deadline) >= 0;
}

uint32_t setup_fast_left_ms() {
  if (pb_setup_slow()) {
    return 0;
  }
  const uint32_t deadline = setup_deadline_ms();
  const uint32_t now = pb_millis();
  return static_cast<int32_t>(now - deadline) >= 0 ? 0 : deadline - now;
}

[[maybe_unused]] std::string url_missing_detail() {
  std::string detail = "PAPERBOY URL NOT CONFIGURED";
  if (net_connected()) {
    const std::string ip = net_ip();
    if (!ip.empty()) {
      detail += "\nOPEN http://" + ip + "/";
    }
  }
  return detail;
}

[[maybe_unused]] std::string missing_detail(const Provision &p, const std::string &base) {
  if (p.wifi_ssid.empty() && base.empty()) {
    return "WIFI AND PAPERBOY URL MISSING";
  }
  if (p.wifi_ssid.empty()) {
    return "WIFI NOT CONFIGURED";
  }
  return url_missing_detail();
}

[[maybe_unused]] void set_input_enabled(bool enabled) {
  g_input_enabled.store(enabled);
  touch_set_enabled(enabled);
  if (!enabled) {
    g_pending_button.store(false);
    g_pending_touch.store(false);
  }
}

[[maybe_unused]] void input_task(void *) {
  for (;;) {
    const bool enabled = g_input_enabled.load();
    const bool button_queued = board_poll_buttons(enabled);
    bool touch_queued = false;
    if (enabled) {
      touch_queued = touch_poll();
    }
    if (button_queued) {
      g_pending_button.store(true);
    }
    if (touch_queued) {
      g_pending_touch.store(true);
    }
    vTaskDelay(pdMS_TO_TICKS(20));
  }
}

#if !PAPERBOY_SELFTEST && !BOARD_TEXT_DISPLAY
[[maybe_unused]] void wifi_preconnect_task(void *) {
  net_init();
  net_connect(g_preconnect_prov, true, 5000);
  g_preconnect_done.store(true);
  vTaskDelete(nullptr);
}
#endif

bool poll_inputs(bool allow_events) {
  bool queued = false;
  bool input_seen = false;
  if (g_pending_button.exchange(false)) {
    input_seen = true;
    if (allow_events) {
      g_wake_reason = "button";
      queued = true;
    }
  }
  if (g_pending_touch.exchange(false)) {
    input_seen = true;
    if (allow_events) {
      if (g_wake_reason != "button") {
        g_wake_reason = "touch";
      }
      queued = true;
    }
  }
  if (input_seen) {
    note_local_activity();
    if (allow_events) {
      motion_wake_note_input();
    }
  }
  return queued;
}

template <typename Paint>
void show_setup_screen(const std::string &key, Paint paint) {
  if (!display_ready()) {
    return;
  }
  if (pb_setup_shown_matches(key)) {
    return;
  }
  g_buffer_valid = false;
  if (paint()) {
    pb_set_setup_shown(key);
  } else {
    pb_clear_setup_shown();
  }
}

void show_diagnostic(const std::string &text) {
  show_setup_screen(text, [&]() { return display_show_setup(text); });
}

std::string setup_text(const std::string &detail, const Provision &p, const std::string &base, const std::string &mac) {
#if BOARD_TEXT_DISPLAY
  // The 20 x 4 panel shows a short setup screen; the shared wrapper fits it.
  if (!detail.empty()) {
    return detail + "\nCode " + p.web_code;
  }
  if (p.wifi_ssid.empty()) {
    return "Setup: join Wi-Fi\n" + captive_ssid() + "\nCode " + p.web_code;
  }
  if (base.empty()) {
    std::string ip = net_connected() ? net_ip() : std::string();
    if (ip.empty()) {
      ip = net_portal_ip();
    }
    return "Setup: open\nhttp://" + ip + "/\nPaperboy URL\nCode " + p.web_code;
  }
  return "Setup\n" + base + "\nMAC " + mac + "\nCode " + p.web_code;
#else
  std::string t;
  if (!detail.empty()) {
    t += detail;
    t += "\n";
  }
  if (pb_setup_slow()) {
    t += "RETRYING IN 5 MINUTES\n";
  }
  t += "WIFI: " + (p.wifi_ssid.empty() ? std::string("(NOT SET)") : p.wifi_ssid) + "\n";
  t += "URL: " + (base.empty() ? std::string("(NOT SET)") : base) + "\n";
  t += "MAC: " + mac + "\n";
  if (!p.web_code.empty()) {
    t += "WEB CODE: " + p.web_code + "\n";
  }
  if (p.wifi_ssid.empty() && captive_active()) {
    t += "HOTSPOT: " + captive_ssid() + "\n";
    t += "OPEN http://" + net_portal_ip() + "/\n";
  }
  t += "SERIAL 115200 UART0 / USB IMPROV\n";
  t += " WIFI \"SSID\" \"PASSWORD\" / URL <PAPERBOY-URL>\n";
  t += " SHOW / CLEAR";
  return t;
#endif
}

std::string setup_screen_key(const char *name, const std::string &first, const std::string &second,
                             const std::string &web_code, const std::string &mac, bool slow) {
  std::string key = name;
  key += '\n';
  key += first;
  key += '\n';
  key += second;
  key += '\n';
  key += web_code;
  key += '\n';
  key += mac;
  key += slow ? "\nslow" : "\nfast";
  return key;
}

[[maybe_unused]] void show_missing_setup(const Provision &p, const std::string &base, const std::string &mac) {
  const bool slow = pb_setup_slow();
  if (p.wifi_ssid.empty()) {
    if (captive_active()) {
      const std::string hotspot = captive_ssid();
      const std::string portal = net_portal_ip();
      if (!hotspot.empty() && !portal.empty()) {
        const std::string address = "http://" + portal;
        const std::string key = setup_screen_key("wifi", hotspot, address, p.web_code, mac, slow);
        show_setup_screen(key, [&]() {
          return display_show_setup_wifi(hotspot, address, p.web_code, mac, slow);
        });
        return;
      }
    }
  } else if (net_connected()) {
    const std::string ip = net_ip();
    if (!ip.empty()) {
      const std::string address = "http://" + ip;
      const std::string key = setup_screen_key("url", address, p.wifi_ssid, p.web_code, mac, slow);
      show_setup_screen(key, [&]() {
        return display_show_setup_url(address, p.wifi_ssid, p.web_code, mac, slow);
      });
      return;
    }
  }
  show_diagnostic(setup_text(missing_detail(p, base), p, base, mac));
}

std::string setup_detail_message(const SetupDetail &detail) {
  switch (detail.kind) {
    case SetupDetailKind::Pairing:
      return "PAIRING CODE\n" + detail.code + "\nENTER IT IN THE DEVICE EDITOR";
    case SetupDetailKind::Unknown:
      return "PAPERBOY DOES NOT KNOW THIS DISPLAY\nCLAIM IT IN THE DEVICES TAB";
    case SetupDetailKind::Server:
      return "SERVER UNREACHABLE " +
             (detail.status > 0 ? std::string("HTTP ") + std::to_string(detail.status) : "NO RESPONSE");
    case SetupDetailKind::None:
      break;
  }
  return "";
}

void show_setup_detail(const SetupDetail &detail, const Provision &p, const std::string &base,
                       const std::string &mac) {
  if (detail.empty()) {
    return;
  }
  if (detail.kind == SetupDetailKind::Pairing) {
    const bool slow = pb_setup_slow();
    const std::string key = setup_screen_key("pair", detail.code, "", p.web_code, mac, slow);
    show_setup_screen(key, [&]() {
      return display_show_setup_pairing(detail.code, p.web_code, mac, slow);
    });
    return;
  }
  show_diagnostic(setup_text(setup_detail_message(detail), p, base, mac));
}

bool wait_setup_slice(uint32_t ms) {
  // Returns true when a serial command changed the provisioning.
  const uint32_t start = pb_millis();
  while (pb_millis() - start < ms) {
    if (poll_provision()) {
      return true;
    }
    poll_web_activity();
    poll_web_actions();
    const uint32_t elapsed = pb_millis() - start;
    const uint32_t left = elapsed < ms ? ms - elapsed : 0;
    vTaskDelay(pdMS_TO_TICKS(left < 20 ? left : 20));
  }
  return poll_provision();
}

bool ensure_clock(const std::string &base) {
  if (!pb_needs_clock(base) || pb_clock_valid()) {
    return true;
  }
  if (!net_connected()) {
    return false;
  }
  return net_wait_for_clock(base, 10000);
}

[[maybe_unused]] SetupWait register_until_key(const std::string &base, Provision &prov, const std::string &mac,
                                             SetupDetail &detail) {
  uint32_t next_try = pb_millis();
  bool first_attempt = true;
  for (;;) {
    poll_provision();
    Provision p = provision_get();
    const std::string b = pb_base(p.url);
    if (p.wifi_ssid.empty() || b.empty() || b != base || p.wifi_ssid != prov.wifi_ssid ||
        p.wifi_pass != prov.wifi_pass) {
      return SetupWait::Changed;
    }
    if (!net_connected()) {
      return SetupWait::Changed;
    }
    if (!p.key.empty()) {
      g_setup_detail.clear();
      pb_clear_setup();
      return SetupWait::Done;
    }
    if (pb_needs_clock(b) && !pb_clock_valid()) {
      if (!ensure_clock(b)) {
        return SetupWait::Changed;
      }
    }
    const uint32_t now = pb_millis();
    if (!first_attempt && static_cast<int32_t>(now - next_try) < 0) {
      if (setup_fast_expired()) {
        pb_set_setup_slow(true);
        return SetupWait::Timeout;
      }
      uint32_t slice = next_try - now;
      const uint32_t fast_left = setup_fast_left_ms();
      if (fast_left < slice) {
        slice = fast_left;
      }
      if (wait_setup_slice(slice < 100 ? slice : 100)) {
        return SetupWait::Changed;
      }
      continue;
    }
    first_attempt = false;
    if (!detail.empty()) {
      show_setup_detail(detail, p, b, mac);
    }

    std::string key;
    std::string code;
    int status = 0;
    const RegisterResult result = net_register(b, mac, pb_session(), key, code, status);
    if (result == RegisterResult::Registered && !key.empty()) {
      provision_set_key(key);
      pb_set_pair_code("");
      g_setup_detail.clear();
      pb_clear_setup();
      ESP_LOGI(TAG, "registered with Paperboy");
      return SetupWait::Done;
    }
    if (result == RegisterResult::Pairing) {
      pb_set_pair_code(code);
      detail = pairing_detail(code);
      start_setup_reason("pair");
      ESP_LOGW(TAG, "registration refused: HTTP 403, pairing code %s", code.c_str());
    } else if (result == RegisterResult::Unknown) {
      detail = unknown_detail();
      start_setup_reason("unknown");
      ESP_LOGW(TAG, "registration refused: HTTP 403, unknown display");
    } else {
      detail = server_detail(status);
      start_setup_reason("url");
      pb_note_for_next_wake("registration request failed");
      ESP_LOGW(TAG, "registration request failed");
    }
    g_setup_detail = detail;
    show_setup_detail(detail, p, b, mac);
    if (pb_setup_slow() || setup_fast_expired()) {
      pb_set_setup_slow(true);
      return SetupWait::Timeout;
    }
    next_try = pb_millis() + SETUP_RETRY_INTERVAL_MS;
  }
}

void signal_alerts() {
  if (g_beep_pending) {
    g_beep_pending = false;
    board_beep();
  }
  if (g_blink_pending) {
    g_blink_pending = false;
    board_blink();
  }
}

bool allocate_download_buffer() {
  if (g_download_buf != nullptr) {
    return true;
  }
  g_download_buf = static_cast<uint8_t *>(heap_caps_malloc(DOWNLOAD_BUF_SIZE, MALLOC_CAP_SPIRAM | MALLOC_CAP_8BIT));
  return g_download_buf != nullptr;
}

bool apply_waveform_mode(const std::string &value, const char *name, PanelLutMode &mode) {
  if (value == "register") {
    mode = PanelLutMode::Register;
    return true;
  }
  if (value == "otp") {
    mode = PanelLutMode::Otp;
    return true;
  }
  ESP_LOGW(TAG, "sync settings: ignoring %s %s", name, value.c_str());
  return false;
}

void apply_sync_settings(const PbSyncAnswer &ans) {
  if (ans.has_touch_wake && touch_supported()) {
    if (touch_wake_enabled() != ans.touch_wake) {
      if (touch_wake_set_enabled(ans.touch_wake)) {
        ESP_LOGI(TAG, "touch wake from server: %s", ans.touch_wake ? "enabled" : "disabled");
      }
    }
  }
  if (ans.has_motion_wake && board_motion_wake_supported()) {
    if (motion_wake_enabled() != ans.motion_wake) {
      if (motion_wake_set_enabled(ans.motion_wake)) {
        ESP_LOGI(TAG, "motion wake from server: %s", ans.motion_wake ? "enabled" : "disabled");
      }
    }
  }
  if (!display_panel_settings_supported()) {
    return;
  }
  PanelSettings next = display_panel_settings();
  bool update = false;
  if (ans.has_panel_invert) {
    next.invert_colors = ans.panel_invert;
    update = true;
  }
  if (!ans.panel_gray4_waveform.empty() &&
      apply_waveform_mode(ans.panel_gray4_waveform, "panel_gray4_waveform", next.gray4_lut_mode)) {
    update = true;
  }
  if (!ans.panel_mono_waveform.empty() &&
      apply_waveform_mode(ans.panel_mono_waveform, "panel_mono_waveform", next.mono_lut_mode)) {
    update = true;
  }
  if (update && display_set_panel_settings(next)) {
    g_panel_settings_changed = true;
    ESP_LOGI(TAG, "panel settings from server: invert=%d gray4=%s mono=%s", next.invert_colors ? 1 : 0,
             next.gray4_lut_mode == PanelLutMode::Otp ? "otp" : "register",
             next.mono_lut_mode == PanelLutMode::Otp ? "otp" : "register");
  }
}

int do_sync_once(const std::string &base) {
  // One attempt: readings and battery are measured before the request; a
  // failed SHT40 read sends no value.
  PbBattery battery = sensors_read_battery();
  PbReadings readings;
  float temperature = NAN;
  float humidity = NAN;
  if (sensors_read_sht40(temperature, humidity)) {
    readings.emplace_back("temperature", temperature);
    readings.emplace_back("humidity", humidity);
    display_set_temperature(temperature);
  }
  const std::string power = board_usb_power() ? "mains" : "battery";
  const std::string body = pb_sync_body(PAPERBOY_FW_VERSION, PAPERBOY_HARDWARE, g_wake_reason, net_rssi(), battery,
                                        readings, power, PARTIAL_SUPPORTED, g_buffer_valid);
  std::string answer;
  int status = 0;
  const SyncResult result = net_sync(base, provision_get().key, body, answer, status);
  if (result == SyncResult::Unauthorized) {
    ESP_LOGW(TAG, "key rejected, registering again");
    provision_clear_key();
    return 2;
  }
  if (result != SyncResult::Ok) {
    const std::string note =
        status > 0 ? "sync answered HTTP " + std::to_string(status) : std::string("sync request failed");
    pb_note_for_next_wake(note);
    if (status > 0) {
      ESP_LOGW(TAG, "sync: HTTP %d", status);
    } else {
      ESP_LOGW(TAG, "sync request failed");
    }
    return 0;
  }
  PbSyncAnswer ans;
  if (!pb_parse_sync_answer(answer, ans)) {
    ESP_LOGW(TAG, "sync answer is not valid JSON");
    pb_note_for_next_wake("sync answer invalid");
    return 0;
  }
  g_image_path = ans.image_path;
  g_image_hash = ans.image_hash;
  // The server marks the expose overlay as "mono" for every image device.
  // Sticky paints it through the dither to its 1 bpp mono buffer; E1003 keeps
  // the 16-level overlay in its persistent gray16 page buffer and uses
  // partial GC16 rectangles for patches (ADR 0229).
  g_overlay_mode = ans.image_mode == "mono";
  g_patch_count = g_overlay_mode ? ans.patch_count : 0;
  for (int i = 0; i < g_patch_count; i++) {
    g_patches[i] = ans.patches[i];
  }
  g_listen_s = ans.listen_s;
  g_stay_awake = !ans.sleep;
  g_beep_pending = ans.beep;
  g_blink_pending = ans.blink;
  pb_set_refresh_s(ans.refresh_s);
  pb_set_rotation(ans.rotation);
  pb_set_clock(ans.time);
  apply_sync_settings(ans);
  if (ans.has_firmware) {
    if (ans.fw_family == PB_FIRMWARE_FAMILY) {
      g_fw_version_offer = ans.fw_version;
      g_fw_path = ans.fw_path;
      g_fw_md5 = ans.fw_md5;
      g_fw_manifest = ans.fw_manifest;
    } else {
      // Own firmware accepts only an offer of its own family (ADR 0232).
      g_fw_version_offer.clear();
      g_fw_path.clear();
      g_fw_md5.clear();
      g_fw_manifest = PbOtaManifest();
      ESP_LOGW(TAG, "firmware offer %s refused: family is not '%s'", ans.fw_version.c_str(), PB_FIRMWARE_FAMILY);
      pb_note_for_next_wake("firmware offer refused: not family idf");
    }
  } else {
    g_fw_version_offer.clear();
    g_fw_path.clear();
    g_fw_md5.clear();
    g_fw_manifest = PbOtaManifest();
  }
  if (ans.has_wake) {
    pb_set_wake(ans.wake_reason, static_cast<uint32_t>(ans.wake_after_s));
  } else {
    pb_clear_wake();
  }
  pb_sync_done();
  ota_sync_ok();
  ESP_LOGI(TAG, "image %s, refresh %d s, listen %d s, sleep %s", ans.image_path.c_str(), ans.refresh_s,
           ans.listen_s, ans.sleep ? "yes" : "no");
  if (ans.image_path.empty()) {
    pb_note_for_next_wake("sync answer without image");
    ESP_LOGW(TAG, "sync answer has no image path");
    return 0;
  }
  return 1;
}

int do_sync_attempts(const std::string &base) {
  int result = 0;
  int attempts = 0;
  while (result == 0 && attempts < 3) {
    attempts++;
    result = do_sync_once(base);
    if (result == 0 && attempts < 3) {
      vTaskDelay(pdMS_TO_TICKS(2000));
    }
  }
  return result;
}

[[maybe_unused]] CycleOutcome sync_and_show(const std::string &base) {
  g_image_path.clear();
  g_image_hash.clear();
  g_overlay_mode = false;
  g_patch_count = 0;
  g_panel_settings_changed = false;
  g_beep_pending = false;
  g_blink_pending = false;
  g_fw_path.clear();
  g_fw_md5.clear();
  g_fw_version_offer.clear();
  g_fw_manifest = PbOtaManifest();
  g_setup_detail.clear();

  int result = do_sync_attempts(base);
  bool need_setup = false;
  if (result == 2) {
    std::string key;
    std::string code;
    int status = 0;
    const std::string mac = pb_mac_pretty();
    const RegisterResult reg = net_register(base, mac, pb_session(), key, code, status);
    if (reg == RegisterResult::Registered && !key.empty()) {
      provision_set_key(key);
      pb_set_pair_code("");
      pb_clear_setup();
      result = do_sync_attempts(base);
    } else {
      result = 0;
      need_setup = true;
      if (reg == RegisterResult::Pairing) {
        pb_set_pair_code(code);
        g_setup_detail = pairing_detail(code);
        start_setup_reason("pair");
      } else if (reg == RegisterResult::Unknown) {
        g_setup_detail = unknown_detail();
        start_setup_reason("unknown");
      } else {
        g_setup_detail = server_detail(status);
        start_setup_reason("url");
      }
    }
  }
  if (need_setup) {
    pb_time("sync");
    return CycleOutcome::NeedSetup;
  }
  pb_time("sync");
  if (result != 1) {
    pb_note_sync_failure();
    return CycleOutcome::SleepNow;
  }
  pb_clear_setup();

  if (!g_fw_path.empty() && !g_fw_md5.empty()) {
    ESP_LOGI(TAG, "firmware update %s -> %s", PAPERBOY_FW_VERSION, g_fw_version_offer.c_str());
    g_buffer_valid = false;
    const bool ok = ota_install(base, g_fw_version_offer, g_fw_path, g_fw_md5, g_fw_manifest);
    if (!ok) {
      // The next sync reports the failure; repaint the page over the update
      // screen on this wake and keep going.
      g_fw_path.clear();
      g_fw_md5.clear();
      g_fw_version_offer.clear();
      g_fw_manifest = PbOtaManifest();
    }
  }

  if (display_ready() && pb_unchanged(g_image_hash)) {
    if (g_panel_settings_changed) {
      if (display_apply_settings_and_repaint()) {
        ESP_LOGI(TAG, "display settings applied and panel repainted");
      } else {
        ESP_LOGW(TAG, "display settings repaint failed");
      }
      g_panel_settings_changed = false;
    }
    ESP_LOGI(TAG, "content unchanged, not repainting");
    pb_time("unchanged");
    pb_clear_setup_shown();
    signal_alerts();
    poll_inputs(true);
    if (pb_has_events()) {
      return CycleOutcome::Resync;
    }
    return CycleOutcome::Done;
  }

  if (!allocate_download_buffer()) {
    pb_note_for_next_wake("image buffer allocation failed");
    ESP_LOGE(TAG, "image download buffer allocation in PSRAM failed");
    return CycleOutcome::SleepNow;
  }
  // The page image is in page orientation; the panel buffer follows the
  // compiled board mounting plus the server rotation.
  const int total_rotation = (BOARD_COMPILED_ROTATION + pb_get_rotation()) % 360;
  bool painted = false;

  if (g_overlay_mode && g_patch_count > 0 && g_buffer_valid) {
    bool patches_ok = true;
    for (int i = 0; i < g_patch_count; i++) {
      const PbPatch &patch = g_patches[i];
      size_t patch_len = 0;
      int patch_status = 0;
      const ImageResult pir = net_download_image(base, patch.path, provision_get().key, g_download_buf,
                                                 DOWNLOAD_BUF_SIZE, patch_len, patch_status);
      if (pir != ImageResult::Ok) {
        if (pir == ImageResult::TooLarge) {
          pb_note_for_next_wake("patch too large: " + patch.path);
          ESP_LOGE(TAG, "patch is too large for the image buffer");
        } else {
          pb_note_for_next_wake("patch download failed: " + patch.path);
          ESP_LOGE(TAG, "patch download failed (HTTP %d)", patch_status);
        }
        patches_ok = false;
        break;
      }
      const DecodeResult pdec = display_decode_qoi_patch(
          g_download_buf, patch_len, total_rotation, patch.x, patch.y, patch.width, patch.height);
      if (pdec != DecodeResult::Ok) {
        pb_note_for_next_wake("patch invalid: " + patch.path);
        ESP_LOGE(TAG, "patch is not a complete QOI image or does not fit the rotated display");
        patches_ok = false;
        break;
      }
    }
    if (patches_ok) {
      pb_time("image");
      if (!display_paint_overlay_partial()) {
        pb_note_for_next_wake("panel refresh failed");
        ESP_LOGE(TAG, "panel refresh failed");
        g_buffer_valid = false;
        return CycleOutcome::SleepNow;
      }
      pb_time("paint");
      g_buffer_valid = true;
      painted = true;
    } else {
      // A failed patch may have changed part of the overlay buffer; the full
      // overlay below clears and rewrites it.
      g_buffer_valid = false;
    }
  }

  if (!painted && g_overlay_mode) {
    g_buffer_valid = false;
    size_t len = 0;
    int status = 0;
    const uint32_t download_start = pb_millis();
    const ImageResult ir = net_download_image(base, g_image_path, provision_get().key, g_download_buf,
                                              DOWNLOAD_BUF_SIZE, len, status);
    pb_time_part("image-download", download_start);
    if (ir != ImageResult::Ok) {
      if (ir == ImageResult::TooLarge) {
        pb_note_for_next_wake("page not paintable: " + g_image_path);
        ESP_LOGE(TAG, "page is too large for the image buffer");
      } else {
        pb_note_for_next_wake("image download failed: " + g_image_path);
        ESP_LOGE(TAG, "image download failed (HTTP %d)", status);
      }
      return CycleOutcome::SleepNow;
    }
    const uint32_t decode_start = pb_millis();
    const DecodeResult decode = display_decode_qoi_overlay(g_download_buf, len, total_rotation);
    pb_time_part("image-decode", decode_start);
    if (decode == DecodeResult::NotQoi) {
      pb_note_for_next_wake("page not paintable: " + g_image_path);
      ESP_LOGE(TAG, "page is not a complete QOI image");
      return CycleOutcome::SleepNow;
    }
    if (decode == DecodeResult::DoesNotFit) {
      pb_note_for_next_wake("page does not fit the rotated display; check rotation");
      ESP_LOGE(TAG, "page size does not fit the rotated display");
      return CycleOutcome::SleepNow;
    }
    if (decode != DecodeResult::Ok) {
      pb_note_for_next_wake("page not paintable: " + g_image_path);
      ESP_LOGE(TAG, "overlay QOI decode failed");
      return CycleOutcome::SleepNow;
    }
    pb_time("image");
    if (!display_paint_overlay_full()) {
      pb_note_for_next_wake("panel refresh failed");
      ESP_LOGE(TAG, "panel refresh failed");
      return CycleOutcome::SleepNow;
    }
    pb_time("paint");
    g_buffer_valid = true;
    painted = true;
  }

  if (!painted) {
    g_buffer_valid = false;
    size_t len = 0;
    int status = 0;
    const uint32_t download_start = pb_millis();
    const ImageResult ir =
        net_download_image(base, g_image_path, provision_get().key, g_download_buf, DOWNLOAD_BUF_SIZE, len, status);
    pb_time_part("image-download", download_start);
    if (ir != ImageResult::Ok) {
      if (ir == ImageResult::TooLarge) {
        pb_note_for_next_wake("page not paintable: " + g_image_path);
        ESP_LOGE(TAG, "page is too large for the image buffer");
      } else {
        pb_note_for_next_wake("image download failed: " + g_image_path);
        ESP_LOGE(TAG, "image download failed (HTTP %d)", status);
      }
      return CycleOutcome::SleepNow;
    }
    const uint32_t decode_start = pb_millis();
    const DecodeResult decode = display_decode_qoi(g_download_buf, len, total_rotation);
    pb_time_part("image-decode", decode_start);
    if (decode == DecodeResult::NotQoi) {
      pb_note_for_next_wake("page not paintable: " + g_image_path);
      ESP_LOGE(TAG, "page is not a complete QOI image");
      return CycleOutcome::SleepNow;
    }
    if (decode == DecodeResult::DoesNotFit) {
      pb_note_for_next_wake("page does not fit the rotated display; check rotation");
      ESP_LOGE(TAG, "page size does not fit the rotated display");
      return CycleOutcome::SleepNow;
    }
    // The timing boundary for "image" includes download, decode and rotation
    // into the panel buffer (not the panel refresh).
    pb_time("image");
    if (!display_paint_panel()) {
      pb_note_for_next_wake("panel refresh failed");
      ESP_LOGE(TAG, "panel refresh failed");
      return CycleOutcome::SleepNow;
    }
    pb_time("paint");
    // E1003 keeps the painted page in its persistent gray16 buffer for later
    // expose overlay patches (ADR 0229); Sticky and E1001 do not.
    g_buffer_valid = BOARD_PERSISTENT_FRAME_BUFFER;
    painted = true;
  }
  if (g_panel_settings_changed) {
    display_clear_pending_settings_repaint();
    g_panel_settings_changed = false;
  }
  pb_remember(g_image_hash);
  pb_clear_setup_shown();
  signal_alerts();
  poll_inputs(true);
  if (pb_has_events()) {
    return CycleOutcome::Resync;
  }
  return CycleOutcome::Done;
}

bool handle_panel_settings_repaint() {
  if (!display_pending_settings_repaint()) {
    return false;
  }
  if (display_apply_settings_and_repaint()) {
    ESP_LOGI(TAG, "display settings applied and panel repainted");
  } else {
    ESP_LOGW(TAG, "display settings repaint failed");
  }
  return true;
}

WaitOutcome wait_window(uint32_t ms, bool check_wifi, bool extend_activity = true) {
  uint32_t deadline = pb_millis() + ms;
  for (;;) {
    if (poll_provision()) {
      return WaitOutcome::Restart;
    }
    poll_web_activity();
    poll_web_actions();
    if (g_manual_sleep) {
      return WaitOutcome::Sleep;
    }
    handle_panel_settings_repaint();
    if (extend_activity) {
      uint32_t activity_deadline = 0;
      if (activity_deadline_ms(activity_deadline) &&
          static_cast<int32_t>(activity_deadline - deadline) > 0) {
        deadline = activity_deadline;
      }
    }
    if (check_wifi && !net_connected()) {
      return WaitOutcome::Restart;
    }
    if (poll_inputs(true)) {
      return WaitOutcome::Resync;
    }
    const uint32_t now = pb_millis();
    if (static_cast<int32_t>(now - deadline) >= 0) {
      return WaitOutcome::Timeout;
    }
    const uint32_t left = deadline - now;
    vTaskDelay(pdMS_TO_TICKS(left < 20 ? left : 20));
  }
}

WaitOutcome wait_until_sleepable() {
  const uint32_t now = pb_millis();
  uint32_t deadline = now;
  if (g_power_on_deadline_ms != 0 &&
      static_cast<int32_t>(g_power_on_deadline_ms - deadline) > 0) {
    deadline = g_power_on_deadline_ms;
  }
  uint32_t activity_deadline = 0;
  if (activity_deadline_ms(activity_deadline) &&
      static_cast<int32_t>(activity_deadline - deadline) > 0) {
    deadline = activity_deadline;
  }
  const uint32_t ms = static_cast<int32_t>(deadline - now) > 0 ? deadline - now : 0;
  const WaitOutcome w = wait_window(ms, false, true);
  if (w == WaitOutcome::Sleep) {
    return WaitOutcome::Timeout;
  }
  return w;
}

WaitOutcome sleep_device(uint32_t seconds, bool wait_idle = true) {
  for (;;) {
    poll_provision_activity();
    poll_web_activity();
    poll_web_actions();
    handle_panel_settings_repaint();
    if (poll_provision()) {
      return WaitOutcome::Restart;
    }
    uint32_t activity_deadline = 0;
    const uint32_t now = pb_millis();
    const bool power_on_pending = g_power_on_deadline_ms != 0 &&
                                   static_cast<int32_t>(g_power_on_deadline_ms - now) > 0;
    if (wait_idle && !g_manual_sleep && (power_on_pending || activity_deadline_ms(activity_deadline))) {
      const WaitOutcome quiet = wait_until_sleepable();
      if (quiet != WaitOutcome::Timeout) {
        return quiet;
      }
      continue;
    }
    if (poll_inputs(true)) {
      return WaitOutcome::Resync;
    }
    if (!ota_note_unconfirmed_start()) {
      ESP_LOGW(TAG, "firmware update awaits sync; retrying instead of sleeping");
      return WaitOutcome::Resync;
    }
    web_stop();
    // A web request or config change can race with the server stop. Re-check
    // before the panel and radio enter deep sleep.
    poll_provision_activity();
    poll_web_activity();
    poll_web_actions();
    if (poll_provision()) {
      web_start();
      return WaitOutcome::Restart;
    }
    const uint32_t after_now = pb_millis();
    const bool power_on_after = g_power_on_deadline_ms != 0 &&
                                static_cast<int32_t>(g_power_on_deadline_ms - after_now) > 0;
    if (wait_idle && !g_manual_sleep && (power_on_after || activity_deadline_ms(activity_deadline))) {
      web_start();
      const WaitOutcome quiet = wait_until_sleepable();
      if (quiet != WaitOutcome::Timeout) {
        return quiet;
      }
      continue;
    }
    if (poll_inputs(true)) {
      web_start();
      return WaitOutcome::Resync;
    }
    // Stop the input task before the digitiser is cleared and put to sleep.
    g_input_enabled.store(false);
    touch_set_enabled(false);
    captive_stop();
    display_sleep();
    pb_note_awake_end();
    board_enter_deep_sleep(seconds);
  }
}

[[maybe_unused]] WaitOutcome wait_after_paint() {
  poll_inputs(true);
  if (pb_has_events()) {
    vTaskDelay(pdMS_TO_TICKS(150));
    poll_inputs(true);
    return WaitOutcome::Resync;
  }
  const uint32_t boot_now = pb_millis();
  const bool power_on_window =
      g_power_on_deadline_ms != 0 && static_cast<int32_t>(g_power_on_deadline_ms - boot_now) > 0;
  if (power_on_window) {
    // Stay awake about three minutes after power-on for the web UI.
    const WaitOutcome w = wait_window(g_power_on_deadline_ms - boot_now, false, true);
    if (w != WaitOutcome::Timeout) {
      return w;
    }
  } else if (g_listen_s > 0) {
    // The server's listen window caps the awake time after a sync. Local
    // input can still trigger a resync, but does not extend this window.
    const WaitOutcome w =
        wait_window(static_cast<uint32_t>(g_listen_s) * 1000U, g_stay_awake, false);
    if (w != WaitOutcome::Timeout) {
      return w;
    }
  }
  if (g_stay_awake) {
    const WaitOutcome w = wait_window(pb_sleep_seconds() * 1000U, true, false);
    if (w != WaitOutcome::Timeout) {
      return w;
    }
    return WaitOutcome::Timer;
  }
  if (power_on_window) {
    // Without a server sync the local idle timeout applies; after power-on a
    // web request extends the awake window by 120 seconds.
    const WaitOutcome quiet = wait_until_sleepable();
    if (quiet != WaitOutcome::Timeout) {
      return quiet;
    }
    return sleep_device(pb_sleep_seconds());
  }
  return sleep_device(pb_sleep_seconds(), false);
}

#if BOARD_TEXT_DISPLAY && !PAPERBOY_SELFTEST
enum class TextSyncOutcome {
  Ok,
  Unauthorized,
  Failed,
};

TextSyncOutcome text_sync_once(const std::string &base, const std::string &reason, PbSyncAnswer &ans) {
  PbBattery battery;
  PbReadings readings;
  const std::string body = pb_sync_body(PAPERBOY_FW_VERSION, PAPERBOY_HARDWARE, reason, net_rssi(), battery,
                                        readings, "mains", false, false);
  std::string answer;
  int status = 0;
  const SyncResult result = net_sync(base, provision_get().key, body, answer, status);
  if (result == SyncResult::Unauthorized) {
    ESP_LOGW(TAG, "key rejected, registering again");
    provision_clear_key();
    ota_note_unconfirmed_start();
    return TextSyncOutcome::Unauthorized;
  }
  if (result != SyncResult::Ok) {
    const std::string note =
        status > 0 ? "sync answered HTTP " + std::to_string(status) : std::string("sync request failed");
    pb_note_for_next_wake(note);
    if (status > 0) {
      ESP_LOGW(TAG, "sync: HTTP %d", status);
    } else {
      ESP_LOGW(TAG, "sync request failed");
    }
    ota_note_unconfirmed_start();
    return TextSyncOutcome::Failed;
  }
  if (!pb_parse_sync_answer(answer, ans)) {
    ESP_LOGW(TAG, "sync answer is not valid JSON");
    pb_note_for_next_wake("sync answer invalid");
    ota_note_unconfirmed_start();
    return TextSyncOutcome::Failed;
  }
  pb_sync_done();
  ota_sync_ok();
  return TextSyncOutcome::Ok;
}

bool wait_for_provision_change(uint32_t ms, const Provision &prov, const std::string &base) {
  // Waits up to ms in one-second slices while polling the portal, UART and
  // web activity. Returns true when the provisioning changed or the base URL
  // differs from the one the wait started with.
  const uint32_t start = pb_millis();
  while (pb_millis() - start < ms) {
    const uint32_t left = ms - (pb_millis() - start);
    if (wait_setup_slice(left < 1000 ? left : 1000)) {
      return true;
    }
    poll_web_activity();
    poll_web_actions();
    const Provision cur = provision_get();
    if (cur.wifi_ssid != prov.wifi_ssid || cur.wifi_pass != prov.wifi_pass || pb_base(cur.url) != base) {
      return true;
    }
  }
  return false;
}

void app_run_text(bool display_ok) {
  net_init();

  const bool healthy = display_ok && pb_nvs_ok();
  ota_boot_check(healthy, PAPERBOY_FW_VERSION);
  pb_note_boot();
  pb_time("boot");

  if (pb_crash_loop_active()) {
    ESP_LOGW(TAG, "crash loop detected; waiting before retrying");
    pb_log("warn", "crash loop: waiting before retrying");
    pb_clear_wake();
    const Provision wait_prov = provision_get();
    wait_for_provision_change(60000, wait_prov, pb_base(wait_prov.url));
  }

  if (!display_ok) {
    pb_clear_shown();
    ESP_LOGE(TAG, "panel init failed; continuing without display");
  } else if (pb_power_on_boot() && display_show_splash()) {
    pb_time("splash");
    vTaskDelay(pdMS_TO_TICKS(1500));
  }
  web_start();
  const std::string mac = pb_mac_pretty();
  std::string sync_reason = "powercycle";
  uint32_t poll_ms = 60000;
  uint32_t next_poll = 0;
  uint32_t next_sync = 0;

  for (;;) {
    if (poll_provision()) {
      pb_set_setup_slow(false);
      g_setup_fast_start = pb_millis();
    }
    poll_web_activity();
    poll_web_actions();
    Provision prov = provision_get();
    std::string base = pb_base(prov.url);

    if (prov.wifi_ssid.empty() || base.empty()) {
      const bool wifi_missing = prov.wifi_ssid.empty();
      start_setup_reason(wifi_missing ? "wifi" : "url");
      if (wifi_missing) {
        if (!captive_active()) {
          net_disconnect_station();
          captive_start();
        }
      } else {
        captive_stop();
        if (!net_connected() || !net_uses(prov)) {
          if (!net_connect(prov, true, 15000)) {
            pb_note_for_next_wake("no Wi-Fi connection");
            ESP_LOGW(TAG, "no Wi-Fi connection");
            ota_note_unconfirmed_start();
            show_diagnostic("No Wi-Fi connection\nRetrying...");
            wait_for_provision_change(5000, prov, base);
            pb_set_setup_slow(false);
            g_setup_fast_start = pb_millis();
            continue;
          }
          pb_clear_setup_shown();
        }
      }
      show_diagnostic(setup_text("", prov, base, mac));
      while (!wait_setup_slice(1000)) {
        poll_web_activity();
        poll_web_actions();
        const Provision cur = provision_get();
        const std::string cur_base = pb_base(cur.url);
        if (!cur.wifi_ssid.empty() && !cur_base.empty()) {
          break;
        }
        if (cur.wifi_ssid != prov.wifi_ssid || cur.wifi_pass != prov.wifi_pass || cur_base != base) {
          break;
        }
        if (!cur.wifi_ssid.empty() && !net_connected()) {
          break;
        }
        show_diagnostic(setup_text("", cur, cur_base, mac));
      }
      pb_set_setup_slow(false);
      g_setup_fast_start = pb_millis();
      continue;
    }

    captive_stop();
    if (!net_connected() || !net_uses(prov)) {
      if (!net_connect(prov, true, 15000)) {
        pb_note_for_next_wake("no Wi-Fi connection");
        ESP_LOGW(TAG, "no Wi-Fi connection");
        ota_note_unconfirmed_start();
        show_diagnostic("No Wi-Fi connection\nRetrying...");
        wait_for_provision_change(5000, prov, base);
        continue;
      }
      pb_clear_setup_shown();
    }

    prov = provision_get();
    base = pb_base(prov.url);
    if (!ensure_clock(base)) {
      pb_note_for_next_wake("no clock for https");
      ESP_LOGW(TAG, "no clock for https; retrying");
      ota_note_unconfirmed_start();
      show_diagnostic("No clock for https\ncheck NTP or use http");
      wait_for_provision_change(5000, prov, base);
      continue;
    }

    if (provision_get().key.empty()) {
      SetupDetail detail = g_setup_detail;
      prov = provision_get();
      base = pb_base(prov.url);
      if (pb_setup_reason().empty() || pb_setup_reason() == "wifi" || pb_setup_reason() == "clock") {
        start_setup_reason("url");
      }
      if (g_setup_fast_start == 0) {
        g_setup_fast_start = pb_millis();
      }
      const SetupWait w = register_until_key(base, prov, mac, detail);
      if (w != SetupWait::Done) {
        if (w == SetupWait::Changed) {
          pb_set_setup_slow(false);
          g_setup_fast_start = pb_millis();
        } else {
          if (!detail.empty()) {
            show_setup_detail(detail, prov, base, mac);
          } else {
            show_diagnostic(setup_text("", prov, base, mac));
          }
          // The fast window expired: keep the setup screen alive and retry one
          // registration every five minutes, like the slow image path.
          if (wait_for_provision_change(SETUP_SLOW_SLEEP_S * 1000U, prov, base)) {
            pb_set_setup_slow(false);
            g_setup_fast_start = pb_millis();
          }
        }
        continue;
      }
      prov = provision_get();
      base = pb_base(prov.url);
    }

    pb_time("wifi");
    next_sync = pb_millis();
    next_poll = pb_millis() + poll_ms;

    for (;;) {
      if (poll_provision()) {
        pb_set_setup_slow(false);
        g_setup_fast_start = pb_millis();
        break;
      }
      poll_web_activity();
      poll_web_actions();
      if (!net_connected()) {
        pb_note_for_next_wake("Wi-Fi connection lost");
        ESP_LOGW(TAG, "Wi-Fi connection lost");
        break;
      }
      const uint32_t now = pb_millis();
      if (static_cast<int32_t>(now - next_sync) >= 0) {
        next_sync = now + 30000;
        PbSyncAnswer ans;
        const TextSyncOutcome outcome = text_sync_once(base, sync_reason, ans);
        pb_time("sync");
        if (outcome == TextSyncOutcome::Unauthorized) {
          break;
        }
        if (outcome == TextSyncOutcome::Ok) {
          pb_clear_setup();
          pb_set_refresh_s(ans.refresh_s);
          pb_set_clock(ans.time);
          if (ans.has_text) {
            if (pb_text_take(ans.text)) {
              display_text_draw();
              pb_time("text");
            }
          } else {
            pb_note_for_next_wake("sync answer without text");
            ESP_LOGW(TAG, "sync answer has no text");
          }
          // Signals run after the paint, also when the text did not change
          // (ADR 0131). The LCD2004 blinks its backlight; beep is a no-op.
          if (ans.beep) {
            board_beep();
          }
          if (ans.blink) {
            board_blink();
          }
          sync_reason = "timer";
          poll_ms = static_cast<uint32_t>(std::max(1, ans.refresh_s)) * 1000U;
          next_poll = pb_millis() + poll_ms;
          next_sync = pb_millis() + static_cast<uint32_t>(std::max(ans.refresh_s, 60)) * 1000U;
          if (ans.has_firmware) {
            if (ans.fw_family == PB_FIRMWARE_FAMILY) {
              const PbTextSnapshot text_before_ota = pb_text_snapshot();
              if (!ota_install(base, ans.fw_version, ans.fw_path, ans.fw_md5, ans.fw_manifest)) {
                pb_text_restore(text_before_ota);
                display_text_draw();
                ESP_LOGW(TAG, "firmware update failed; continuing");
              }
            } else {
              ESP_LOGW(TAG, "firmware offer %s refused: family is not '%s'", ans.fw_version.c_str(),
                       PB_FIRMWARE_FAMILY);
              pb_note_for_next_wake("firmware offer refused: not family idf");
            }
          }
        } else {
          next_sync = pb_millis() + 30000;
        }
        continue;
      }
      if (static_cast<int32_t>(now - next_poll) >= 0) {
        next_poll = now + poll_ms;
        std::string answer;
        int status = 0;
        const TextPollResult result =
            net_text_poll(base, provision_get().key, pb_text_shown_hash(), answer, status);
        pb_time("poll");
        if (result == TextPollResult::Unauthorized) {
          ESP_LOGW(TAG, "key rejected, registering again");
          provision_clear_key();
          break;
        }
        if (result == TextPollResult::Failed) {
          if (status > 0) {
            ESP_LOGW(TAG, "text poll: HTTP %d", status);
          } else {
            ESP_LOGW(TAG, "text poll failed");
          }
        } else if (result == TextPollResult::Ok) {
          PbTextContent content;
          if (pb_parse_text_answer(answer, content)) {
            if (pb_text_take(content)) {
              display_text_draw();
              pb_time("text");
            }
          } else {
            ESP_LOGW(TAG, "text answer is not valid JSON");
          }
        }
        continue;
      }
      if (pb_text_has_scroll() && pb_text_scroll_tick()) {
        display_text_draw();
      }
      uint32_t wait_ms = 20;
      auto consider = [&](uint32_t deadline) {
        const uint32_t n = pb_millis();
        if (static_cast<int32_t>(deadline - n) > 0) {
          const uint32_t delta = deadline - n;
          if (delta < wait_ms) {
            wait_ms = delta;
          }
        }
      };
      consider(next_sync);
      consider(next_poll);
      if (pb_text_has_scroll()) {
        const uint32_t scroll_wait = pb_text_scroll_wait_ms();
        if (scroll_wait < wait_ms) {
          wait_ms = scroll_wait;
        }
      }
      if (wait_ms < 1) {
        wait_ms = 1;
      }
      vTaskDelay(pdMS_TO_TICKS(wait_ms));
    }
  }
}
#endif

}  // namespace

void app_run() {
  const uint32_t boot_start = pb_millis();
  pb_init();
  provision_init();
#if !PAPERBOY_SELFTEST && !BOARD_TEXT_DISPLAY
  // Start polling the buttons before display, touch and network init, so the
  // hold measurement of a wake button ends at the real release. touch_poll is
  // a no-op until touch_init() finishes.
  {
    const Provision p = provision_get();
    const bool enable_inputs = !p.wifi_ssid.empty() && !pb_base(p.url).empty() && !p.key.empty();
    touch_set_enabled(enable_inputs);
    g_input_enabled.store(enable_inputs);
    xTaskCreate(input_task, "input", 6144, nullptr, 5, &g_input_task);
    if (enable_inputs && !pb_crash_loop_active()) {
      g_preconnect_prov = p;
      g_preconnect_done.store(false);
      g_preconnect_started =
          xTaskCreate(wifi_preconnect_task, "wifi", 6144, nullptr, 4, nullptr) == pdPASS;
    }
  }
#endif
  pb_time_part("boot-start", boot_start);
  const uint32_t display_start = pb_millis();
  const bool display_ok = display_init();
  pb_time_part("boot-display", display_start);
  const uint32_t sensors_start = pb_millis();
  sensors_init();
  pb_time_part("boot-sensors", sensors_start);

#if PAPERBOY_SELFTEST
  // Selftest env: no networking, no provisioning; paint color bars and the
  // four-level ramp/ghost pattern for panel bring-up.
  ESP_LOGI(TAG, "selftest firmware %s", PAPERBOY_FW_VERSION);
  if (display_ok) {
    display_run_selftest();
  } else {
    ESP_LOGE(TAG, "selftest skipped: panel init failed");
  }
  for (;;) {
    provision_poll();
    board_poll_buttons(false);
    vTaskDelay(pdMS_TO_TICKS(200));
  }
#elif BOARD_TEXT_DISPLAY
  app_run_text(display_ok);
#else
  const uint32_t touch_start = pb_millis();
  touch_init();
  pb_time_part("boot-touch", touch_start);
  const uint32_t net_start = pb_millis();
  if (g_preconnect_started) {
    while (!g_preconnect_done.load()) {
      vTaskDelay(pdMS_TO_TICKS(1));
    }
  }
  net_init();
  pb_time_part("boot-net", net_start);

  const bool healthy = display_ok && pb_nvs_ok();
  const uint32_t ota_start = pb_millis();
  ota_boot_check(healthy, PAPERBOY_FW_VERSION);
  pb_note_boot();
  pb_time_part("boot-ota", ota_start);
  pb_time("boot");

  if (pb_crash_loop_active()) {
    ESP_LOGW(TAG, "crash loop detected; sleeping instead of starting a cycle");
    pb_log("warn", "crash loop: sleeping");
    pb_clear_wake();
    const uint32_t sleep_s = std::max<uint32_t>(pb_sleep_seconds(), 60U);
    display_sleep();
    pb_note_awake_end();
    board_enter_deep_sleep(sleep_s);
  }

  if (!display_ok) {
    // No panel, no valid shown page: force a repaint on the next wake where
    // display_init() succeeds instead of trusting the RTC shown hash.
    pb_clear_shown();
    ESP_LOGE(TAG, "panel init failed; continuing without display");
  }

  g_wake_reason = board_wake_reason();
  motion_wake_note_boot(g_wake_reason.c_str());
  if (g_wake_reason == "button" || g_wake_reason == "touch") {
    note_local_activity();
  }
  if (g_wake_reason == "powercycle" && pb_power_on_boot() && display_ok) {
    if (display_show_splash()) {
      pb_time("splash");
      vTaskDelay(pdMS_TO_TICKS(5000));
    }
    g_power_on_deadline_ms = pb_millis() + POWER_ON_AWAKE_MS;
  }
  web_start();
  const std::string mac = pb_mac_pretty();

  for (;;) {
    const bool provision_changed = poll_provision();
    poll_web_activity();
    poll_web_actions();
    if (g_manual_sleep) {
      sleep_device(pb_sleep_seconds());
      continue;
    }
    if (provision_changed) {
      pb_set_setup_slow(false);
      g_setup_fast_start = pb_millis();
    }
    Provision prov = provision_get();
    std::string base = pb_base(prov.url);

    if (prov.wifi_ssid.empty() || base.empty()) {
      set_input_enabled(false);
      const bool wifi_missing = prov.wifi_ssid.empty();
      const std::string reason = wifi_missing ? "wifi" : "url";
      start_setup_reason(reason);
      if (wifi_missing) {
        if (!captive_active()) {
          net_disconnect_station();
          captive_start();
        }
      } else {
        captive_stop();
        if (!net_connected() || !net_uses(prov)) {
          if (!net_connect(prov, true, 15000)) {
            pb_note_for_next_wake("no Wi-Fi connection");
            pb_note_sync_failure();
            ESP_LOGW(TAG, "no Wi-Fi connection");
            if (pb_shown_hash().empty()) {
              show_diagnostic(setup_text("NO WIFI CONNECTION\nSLEEPING", prov, base, mac));
            }
            const WaitOutcome quiet = wait_until_sleepable();
            if (quiet != WaitOutcome::Timeout) {
              continue;
            }
            sleep_device(pb_sleep_seconds());
            pb_set_setup_slow(false);
            g_setup_fast_start = pb_millis();
            continue;
          }
          pb_clear_setup_shown();
        }
      }

      if (pb_setup_slow()) {
        show_missing_setup(prov, base, mac);
        const WaitOutcome w = wait_window(SETUP_SLOW_WINDOW_MS, !wifi_missing, true);
        if (w == WaitOutcome::Sleep) {
          sleep_device(pb_sleep_seconds());
          continue;
        }
        if (w != WaitOutcome::Timeout) {
          pb_set_setup_slow(false);
          g_setup_fast_start = pb_millis();
          continue;
        }
        prov = provision_get();
        base = pb_base(prov.url);
        if (!prov.wifi_ssid.empty() && !base.empty()) {
          pb_clear_setup();
          g_setup_detail.clear();
          captive_stop();
          continue;
        }
        show_missing_setup(prov, base, mac);
        const WaitOutcome quiet = wait_until_sleepable();
        if (quiet != WaitOutcome::Timeout) {
          pb_set_setup_slow(false);
          g_setup_fast_start = pb_millis();
          continue;
        }
        sleep_device(SETUP_SLOW_SLEEP_S);
        pb_set_setup_slow(false);
        g_setup_fast_start = pb_millis();
        continue;
      }

      show_missing_setup(prov, base, mac);
      bool window_reset = false;
      while (!setup_fast_expired()) {
        const uint32_t left = setup_fast_left_ms();
        const WaitOutcome w = wait_window(left, !wifi_missing, true);
        if (w == WaitOutcome::Sleep) {
          sleep_device(pb_sleep_seconds());
          break;
        }
        if (w != WaitOutcome::Timeout) {
          window_reset = true;
          break;
        }
      }
      if (g_manual_sleep) {
        continue;
      }
      if (window_reset) {
        pb_set_setup_slow(false);
        g_setup_fast_start = pb_millis();
        continue;
      }
      prov = provision_get();
      base = pb_base(prov.url);
      if (!prov.wifi_ssid.empty() && !base.empty()) {
        pb_clear_setup();
        g_setup_detail.clear();
        captive_stop();
        continue;
      }
      pb_set_setup_slow(true);
      show_missing_setup(prov, base, mac);
      const WaitOutcome quiet = wait_until_sleepable();
      if (quiet != WaitOutcome::Timeout) {
        pb_set_setup_slow(false);
        g_setup_fast_start = pb_millis();
        continue;
      }
      sleep_device(SETUP_SLOW_SLEEP_S);
      pb_set_setup_slow(false);
      g_setup_fast_start = pb_millis();
      continue;
    }

    captive_stop();
    if (!net_connected() || !net_uses(prov)) {
      if (!net_connect(prov, true, 15000)) {
        pb_note_for_next_wake("no Wi-Fi connection");
        pb_note_sync_failure();
        ESP_LOGW(TAG, "no Wi-Fi connection");
        // Keep an existing page on the panel. Only a device that has never
        // shown a page gets the diagnostic text for bring-up.
        if (pb_shown_hash().empty()) {
          show_diagnostic(setup_text("NO WIFI CONNECTION\nSLEEPING", prov, base, mac));
        }
        const WaitOutcome quiet = wait_until_sleepable();
        if (quiet != WaitOutcome::Timeout) {
          continue;
        }
        sleep_device(pb_sleep_seconds());
        continue;
      }
      pb_clear_setup_shown();
    }

    prov = provision_get();
    base = pb_base(prov.url);
    if (!ensure_clock(base)) {
      pb_note_for_next_wake("no clock for https");
      pb_note_sync_failure();
      ESP_LOGW(TAG, "no clock for https; sleeping");
      if (pb_shown_hash().empty()) {
        show_diagnostic(setup_text("NO CLOCK FOR HTTPS\nCHECK NTP OR USE HTTP://", prov, base, mac));
      }
      const WaitOutcome quiet = wait_until_sleepable();
      if (quiet != WaitOutcome::Timeout) {
        continue;
      }
      sleep_device(pb_sleep_seconds());
      continue;
    }

    if (provision_get().key.empty()) {
      set_input_enabled(false);
      SetupDetail detail = g_setup_detail;
      prov = provision_get();
      base = pb_base(prov.url);
      if (pb_setup_reason().empty() || pb_setup_reason() == "wifi" || pb_setup_reason() == "clock") {
        start_setup_reason("url");
      }
      const SetupWait w = register_until_key(base, prov, mac, detail);
      if (w != SetupWait::Done) {
        if (w == SetupWait::Timeout) {
          show_setup_detail(detail, prov, base, mac);
          const WaitOutcome quiet = wait_until_sleepable();
          if (quiet != WaitOutcome::Timeout) {
            pb_set_setup_slow(false);
            g_setup_fast_start = pb_millis();
            continue;
          }
          sleep_device(SETUP_SLOW_SLEEP_S);
          pb_set_setup_slow(false);
          g_setup_fast_start = pb_millis();
          continue;
        } else {
          pb_set_setup_slow(false);
          g_setup_fast_start = pb_millis();
        }
        continue;
      }
      prov = provision_get();
      base = pb_base(prov.url);
    }

    set_input_enabled(true);
    g_wake_reason = pb_take_reason(g_wake_reason);
    poll_inputs(true);
    pb_time("wifi");

    for (;;) {
      if (!net_connected()) {
        break;
      }
      const CycleOutcome out = sync_and_show(base);
      if (out == CycleOutcome::NeedSetup) {
        set_input_enabled(false);
        break;
      }
      if (out == CycleOutcome::Resync) {
        vTaskDelay(pdMS_TO_TICKS(150));
        poll_inputs(true);
        continue;
      }
      if (out == CycleOutcome::SleepNow) {
        if (g_stay_awake) {
          const WaitOutcome w = wait_window(pb_sleep_seconds() * 1000U, true, false);
          if (w == WaitOutcome::Restart) {
            break;
          }
          if (w == WaitOutcome::Resync) {
            continue;
          }
          if (w == WaitOutcome::Sleep) {
            const WaitOutcome deep = sleep_device(pb_sleep_seconds());
            if (deep == WaitOutcome::Restart) {
              break;
            }
            if (deep == WaitOutcome::Resync) {
              continue;
            }
            break;
          }
          // Timeout or Timer: stay awake and sync again as a timer wake.
          g_wake_reason = pb_take_reason("timer");
          pb_time("wifi");
          continue;
        }
        const WaitOutcome quiet = wait_until_sleepable();
        if (quiet == WaitOutcome::Restart) {
          break;
        }
        if (quiet == WaitOutcome::Resync) {
          continue;
        }
        const WaitOutcome deep = sleep_device(pb_sleep_seconds());
        if (deep == WaitOutcome::Restart) {
          break;
        }
        if (deep == WaitOutcome::Resync) {
          continue;
        }
        break;
      }
      // CycleOutcome::Done
      const WaitOutcome w = wait_after_paint();
      if (w == WaitOutcome::Restart) {
        break;
      }
      if (w == WaitOutcome::Resync) {
        continue;
      }
      if (w == WaitOutcome::Sleep) {
        const WaitOutcome deep = sleep_device(pb_sleep_seconds());
        if (deep == WaitOutcome::Restart) {
          break;
        }
        if (deep == WaitOutcome::Resync) {
          continue;
        }
        break;
      }
      if (w == WaitOutcome::Timer) {
        g_wake_reason = pb_take_reason("timer");
        pb_time("wifi");
        continue;
      }
    }
  }
#endif
}
