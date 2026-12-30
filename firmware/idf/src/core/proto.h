// Paperboy device protocol helpers for the ESP-IDF firmware family (ADR 0042,
// 0064, 0102, 0171, 0211, 0227, 0232). The plain C++ state and JSON helpers
// follow firmware/esphome/paperboy.h without the ESPHome dependency.
#pragma once

#include <cstdint>
#include <string>
#include <utility>
#include <vector>

#include "ota_manifest.h"
#include "text.h"

// The family marker sent with register and sync (ADR 0232).
constexpr const char *PB_FIRMWARE_FAMILY = "idf";

constexpr size_t PB_LOG_LINES = 24;
constexpr size_t PB_LOG_MESSAGE = 80;

enum PbLogLevel : uint8_t { PB_LOG_INFO = 0, PB_LOG_WARN = 1, PB_LOG_ERROR = 2 };

struct PbBattery {
  bool has_volts = false;
  float volts = 0.0f;
  bool has_percent = false;
  float percent = 0.0f;
  bool has_mah = false;
  float mah = 0.0f;
  bool has_ma = false;
  float ma = 0.0f;
  int charging = -1;  // 1 charging, 0 idle, -1 unknown
};

using PbReadings = std::vector<std::pair<std::string, float>>;

// One log ring entry exposed to the device web UI (ADR 0171).
struct PbLogEntry {
  uint32_t id = 0;
  uint32_t time = 0;
  uint8_t level = PB_LOG_INFO;
  std::string message;
};

constexpr int PB_MAX_PATCHES = 8;

// One changed rectangle of the open expose overlay (ADR 0229). The firmware
// reads the QOI patch at path and paints it at x/y in page coordinates.
struct PbPatch {
  std::string path;
  int x = 0;
  int y = 0;
  int width = 0;
  int height = 0;
};

struct PbSyncAnswer {
  std::string image_path;
  std::string image_hash;
  int refresh_s = 600;
  int listen_s = 0;
  bool sleep = true;
  bool beep = false;
  bool blink = false;
  int rotation = 0;
  int64_t time = 0;
  bool has_panel_invert = false;
  bool panel_invert = false;
  std::string panel_gray4_waveform;
  std::string panel_mono_waveform;
  bool has_touch_wake = false;
  bool touch_wake = false;
  bool has_motion_wake = false;
  bool motion_wake = false;
  bool has_firmware = false;
  std::string fw_version;
  std::string fw_path;
  std::string fw_md5;
  std::string fw_family;
  PbOtaManifest fw_manifest;  // signed OTA manifest of the own family (ADR 0234)
  bool has_wake = false;
  std::string wake_reason;
  int wake_after_s = 0;
  std::string image_mode;  // "gray4", "gray16", "mono" or empty (panel default)
  PbPatch patches[PB_MAX_PATCHES];
  int patch_count = 0;
  bool has_text = false;
  PbTextContent text;
};

// Lifetime.
void pb_init();
void pb_clear_rtc_state();
bool pb_nvs_ok();
uint32_t pb_session();
std::string pb_mac_pretty();
std::string pb_mac_suffix();
const char *pb_reset_reason();
bool pb_power_on_boot();
bool pb_crash_loop_active();
void pb_note_boot();
uint32_t pb_millis();

// Clock and TLS time.
constexpr int64_t PB_CLOCK_MIN = 1704067200;  // 2024-01-01T00:00:00Z
bool pb_clock_valid();
void pb_set_clock(int64_t epoch);
bool pb_needs_clock(const std::string &base);
bool pb_clock_ready(const std::string &base);

// Log ring and timing lines.
void pb_log(const std::string &level, const std::string &message);
void pb_note_for_next_wake(const std::string &message);
void pb_time(const char *step);
void pb_time_part(const char *step, uint32_t start_ms);
// pb_note_awake_end records the awake time of the phase that ends with the
// next deep sleep. The next sync sends it as awake_ms (issue #995).
void pb_note_awake_end();
std::vector<PbLogEntry> pb_log_entries();  // newest first

// Input events.
bool pb_has_events();
void pb_button(const std::string &role, uint32_t hold_ms);
bool pb_touch_event(int x, int y);
bool pb_swipe_event(const std::string &direction);

// Rotation from the sync answer.
void pb_set_rotation(int deg);
int pb_get_rotation();

// Shown hash and page bookkeeping.
bool pb_unchanged(const std::string &hash);
void pb_remember(const std::string &hash);
void pb_clear_shown();
std::string pb_shown_hash();

// Setup window state kept across deep sleep (ADR 0109).
std::string pb_setup_reason();
void pb_set_setup_reason(const std::string &reason);
bool pb_setup_slow();
void pb_set_setup_slow(bool slow);
bool pb_setup_shown_matches(const std::string &text);
void pb_set_setup_shown(const std::string &text);
void pb_clear_setup_shown();
void pb_clear_setup();

// Pairing code shown during setup (ADR 0109).
void pb_set_pair_code(const std::string &code);
std::string pb_pair_code();

// One-shot wake and sleep duration.
void pb_set_wake(const std::string &reason, uint32_t seconds);
void pb_clear_wake();
void pb_set_refresh_s(int seconds);
uint32_t pb_sleep_seconds();
std::string pb_take_reason(const std::string &fallback);
// A failed sync drops the one-shot wake and backs off from at least 60 s.
void pb_note_sync_failure();

// Sync body and acknowledgement. partial declares the partial overlay
// capability; buffer tells whether the local mono framebuffer still holds the
// image named by shown. The body carries the firmware family marker.
std::string pb_sync_body(const std::string &firmware, const std::string &hardware, const std::string &reason, int rssi,
                         const PbBattery &battery, const PbReadings &readings, const std::string &power, bool partial,
                         bool buffer);
void pb_sync_done();

// JSON parsing of the device API answers (cJSON from ESP-IDF).
std::string pb_json_string(const std::string &s);
bool pb_parse_register(const std::string &body, std::string &key, std::string &pair_code);
bool pb_parse_sync_answer(const std::string &body, PbSyncAnswer &out);
bool pb_parse_text_answer(const std::string &body, PbTextContent &out);

// Wi-Fi fast reconnect cache kept across deep sleep.
bool pb_wifi_cache_get(uint8_t bssid[6], uint8_t &channel);
void pb_wifi_cache_set(const uint8_t bssid[6], uint8_t channel);
void pb_wifi_cache_clear();

// A pending OTA version survives the reboot and tells a rolled-back image that
// the update failed.
void pb_set_pending_ota(const std::string &version);
bool pb_has_pending_ota();
std::string pb_pending_ota();
void pb_clear_pending_ota();
