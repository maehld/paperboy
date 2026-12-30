#include "proto.h"

#include <algorithm>
#include <cmath>
#include <cstdarg>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <ctime>
#include <sys/time.h>

#include <cJSON.h>
#include <esp_attr.h>
#include <esp_err.h>
#include <esp_heap_caps.h>
#include <esp_log.h>
#include <esp_mac.h>
#include <esp_random.h>
#include <esp_system.h>
#include <esp_timer.h>
#include <freertos/FreeRTOS.h>
#include <freertos/semphr.h>
#include <nvs.h>
#include <nvs_flash.h>

#include "reset_policy.h"
#include "retry_policy.h"

namespace {

constexpr const char *TAG = "paperboy";

struct PbLogLine {
  uint32_t id;
  uint32_t time;
  uint8_t level;
  char message[PB_LOG_MESSAGE];
};

// One RTC noinit memory block. RTC_NOINIT keeps it through deep sleep,
// panics, watchdogs and software resets; a cold power loss or lost RTC
// retention leaves unknown bytes. The magic guards that cold start and layout
// changes across firmware changes. The magic is bumped whenever the layout
// changes, and a mismatch resets the block including the shown hash (the
// panel may show an image of the previous firmware).
struct PbRtcState {
  char shown_hash[32];
  int refresh_s;
  int rotation;

  PbLogLine log_lines[PB_LOG_LINES];
  uint8_t log_head;
  uint8_t log_count;
  uint32_t log_seq;
  uint32_t log_sent;
  uint32_t log_queued;

  uint32_t event_seq;
  uint32_t event_sent;
  char event_queue[1200];

  char next_reason[16];
  uint32_t next_s;

  uint32_t session;

  uint8_t wifi_bssid[6];
  uint8_t wifi_channel;
  uint8_t wifi_fast_valid;

  char setup_reason[16];
  uint32_t setup_shown_hash;
  uint8_t setup_slow;

  uint8_t sync_failures;

  // last_awake_ms is the time from boot to the deep sleep of the phase that
  // just ended. The next sync sends it as awake_ms, so Paperboy can show how
  // long the display was awake (issue #995).
  uint32_t last_awake_ms;
};

// The pending OTA version lives in NVS, not RTC memory: a bootloader rollback
// resets the RTC block. "IDF7" bumps the RTC layout for the awake time
// (issue #995).
constexpr uint32_t PB_RTC_MAGIC = 0x49444637;  // "IDF7"

RTC_NOINIT_ATTR static PbRtcState pb_rtc;
RTC_NOINIT_ATTR static uint32_t pb_rtc_magic;

static bool s_nvs_ok = false;
static uint8_t s_crash_count = 0;
static bool s_crash_loop = false;
static int s_rotation = 0;
static uint32_t s_time_last = 0;
static char s_pair_code[16] = {};
static SemaphoreHandle_t s_lock = nullptr;

struct PbLock {
  PbLock() {
    if (s_lock != nullptr) {
      xSemaphoreTakeRecursive(s_lock, portMAX_DELAY);
    }
  }
  ~PbLock() {
    if (s_lock != nullptr) {
      xSemaphoreGiveRecursive(s_lock);
    }
  }
};

uint32_t pb_next_session() {
  nvs_handle_t handle;
  if (nvs_open("paperboy", NVS_READWRITE, &handle) != ESP_OK) {
    ESP_LOGW(TAG, "session counter unavailable: nvs_open");
    return 0;
  }
  uint32_t session = 0;
  esp_err_t read = nvs_get_u32(handle, "session", &session);
  if (read != ESP_OK && read != ESP_ERR_NVS_NOT_FOUND) {
    ESP_LOGW(TAG, "session counter unreadable: %s", esp_err_to_name(read));
    nvs_close(handle);
    return 0;
  }
  session++;
  if (session == 0) {
    session++;
  }
  esp_err_t write = nvs_set_u32(handle, "session", session);
  if (write == ESP_OK) {
    write = nvs_commit(handle);
  }
  if (write != ESP_OK) {
    ESP_LOGW(TAG, "session counter not saved: %s", esp_err_to_name(write));
    nvs_close(handle);
    return 0;
  }
  nvs_close(handle);
  return session;
}

PbResetKind reset_kind_from_esp(esp_reset_reason_t reason) {
  switch (reason) {
    case ESP_RST_POWERON:
      return PB_RESET_POWER_ON;
    case ESP_RST_DEEPSLEEP:
      return PB_RESET_DEEP_SLEEP;
    case ESP_RST_SW:
    case ESP_RST_EXT:
      return PB_RESET_CLEAN;
    case ESP_RST_PANIC:
    case ESP_RST_INT_WDT:
    case ESP_RST_TASK_WDT:
    case ESP_RST_WDT:
    case ESP_RST_BROWNOUT:
      return PB_RESET_CRASH;
    default:
      return PB_RESET_OTHER;
  }
}

void crash_count_update_at_boot() {
  if (!s_nvs_ok) {
    s_crash_count = 0;
    s_crash_loop = false;
    return;
  }
  nvs_handle_t handle;
  if (nvs_open("paperboy", NVS_READWRITE, &handle) != ESP_OK) {
    ESP_LOGW(TAG, "crash counter unavailable: nvs_open");
    s_crash_count = 0;
    s_crash_loop = false;
    return;
  }
  uint8_t stored = 0;
  const esp_err_t read = nvs_get_u8(handle, "crash_count", &stored);
  if (read != ESP_OK && read != ESP_ERR_NVS_NOT_FOUND) {
    ESP_LOGW(TAG, "crash counter unreadable: %s", esp_err_to_name(read));
    stored = 0;
  }
  const PbResetKind kind = reset_kind_from_esp(esp_reset_reason());
  const uint8_t next = pb_crash_count_after_boot(stored, kind);
  if (next != stored) {
    esp_err_t write = nvs_set_u8(handle, "crash_count", next);
    if (write == ESP_OK) {
      write = nvs_commit(handle);
    }
    if (write != ESP_OK) {
      ESP_LOGW(TAG, "crash counter not saved: %s", esp_err_to_name(write));
    }
  }
  nvs_close(handle);
  s_crash_count = next;
  s_crash_loop = pb_crash_loop_sleeps(next, kind);
}

void crash_count_clear() {
  if (s_crash_count == 0) {
    return;
  }
  s_crash_count = 0;
  s_crash_loop = false;
  if (!s_nvs_ok) {
    return;
  }
  nvs_handle_t handle;
  if (nvs_open("paperboy", NVS_READWRITE, &handle) != ESP_OK) {
    return;
  }
  esp_err_t write = nvs_set_u8(handle, "crash_count", 0);
  if (write == ESP_OK) {
    write = nvs_commit(handle);
  }
  if (write != ESP_OK) {
    ESP_LOGW(TAG, "crash counter not cleared: %s", esp_err_to_name(write));
  }
  nvs_close(handle);
}

const char *pb_log_level_name(uint8_t level) {
  switch (level) {
    case PB_LOG_WARN:
      return "warn";
    case PB_LOG_ERROR:
      return "error";
    default:
      return "info";
  }
}

bool pb_queue_event(const std::string &json) {
  size_t len = std::strlen(pb_rtc.event_queue);
  if (len + json.size() + 2 >= sizeof(pb_rtc.event_queue)) {
    return false;
  }
  if (len) {
    pb_rtc.event_queue[len++] = ',';
  }
  std::memcpy(pb_rtc.event_queue + len, json.c_str(), json.size() + 1);
  return true;
}

void pb_events_drop_sent() {
  if (pb_rtc.event_queue[0] == 0) {
    return;
  }
  char kept[sizeof(pb_rtc.event_queue)];
  size_t k = 0;
  const char *p = pb_rtc.event_queue;
  while (*p) {
    const char *end = std::strchr(p, '}');
    if (end == nullptr) {
      break;
    }
    uint32_t id = 0;
    if (const char *field = std::strstr(p, "\"id\":"); field != nullptr && field < end) {
      id = static_cast<uint32_t>(std::strtoul(field + 5, nullptr, 10));
    }
    const size_t len = static_cast<size_t>(end - p) + 1;
    if (id > pb_rtc.event_sent) {
      if (k > 0) {
        kept[k++] = ',';
      }
      std::memcpy(kept + k, p, len);
      k += len;
    }
    p = end + 1;
    if (*p == ',') {
      p++;
    }
  }
  kept[k] = 0;
  std::memcpy(pb_rtc.event_queue, kept, k + 1);
}

std::string str_sprintf(const char *fmt, ...) {
  char buf[160];
  va_list ap;
  va_start(ap, fmt);
  std::vsnprintf(buf, sizeof(buf), fmt, ap);
  va_end(ap);
  return std::string(buf);
}

uint32_t pb_hash_text(const std::string &text) {
  uint32_t hash = 2166136261u;
  for (unsigned char c : text) {
    hash ^= c;
    hash *= 16777619u;
  }
  return hash == 0 ? 1u : hash;
}

}  // namespace

uint32_t pb_millis() { return static_cast<uint32_t>(esp_timer_get_time() / 1000ULL); }

void pb_init() {
  if (s_lock == nullptr) {
    s_lock = xSemaphoreCreateRecursiveMutex();
  }
  esp_err_t err = nvs_flash_init();
  if (err == ESP_ERR_NVS_NO_FREE_PAGES || err == ESP_ERR_NVS_NEW_VERSION_FOUND) {
    nvs_flash_erase();
    err = nvs_flash_init();
  }
  s_nvs_ok = (err == ESP_OK);
  if (!s_nvs_ok) {
    ESP_LOGW(TAG, "NVS unavailable: %s", esp_err_to_name(err));
  }
  crash_count_update_at_boot();

  if (pb_rtc_magic == PB_RTC_MAGIC) {
    // The one-shot sleep duration is consumed by the wake that booted. A
    // non-deep-sleep reset also cancels the pending one-shot reason.
    pb_rtc.next_s = 0;
    // A power-on or software reset starts the fast setup window again, while
    // a deep-sleep wake keeps the five-minute retry state (ADR 0109).
    if (esp_reset_reason() != ESP_RST_DEEPSLEEP) {
      pb_rtc.next_reason[0] = 0;
      pb_rtc.setup_reason[0] = 0;
      pb_rtc.setup_slow = 0;
      pb_rtc.setup_shown_hash = 0;
    }
    s_rotation = 0;
    if (pb_rtc.rotation == 90 || pb_rtc.rotation == 180 || pb_rtc.rotation == 270) {
      s_rotation = pb_rtc.rotation;
    }
    return;
  }

  std::memset(&pb_rtc, 0, sizeof(pb_rtc));
  pb_rtc.session = s_nvs_ok ? pb_next_session() : 0;
  pb_rtc.refresh_s = 600;
  pb_rtc.event_seq = 0;
  pb_rtc.event_sent = 0;
  pb_rtc.next_s = 0;
  pb_rtc.wifi_fast_valid = 0;
  pb_rtc.setup_reason[0] = 0;
  pb_rtc.setup_shown_hash = 0;
  pb_rtc.setup_slow = 0;
  pb_rtc.sync_failures = 0;
  // The panel may show an image that this firmware layout does not know: let
  // the next sync repaint it.
  pb_rtc.shown_hash[0] = 0;
  // Write the marker last: a power loss in the middle of the reset must not
  // look like a completed one.
  pb_rtc_magic = PB_RTC_MAGIC;
}

void pb_clear_rtc_state() {
  PbLock lock;
  std::memset(&pb_rtc, 0, sizeof(pb_rtc));
  pb_rtc_magic = 0;
  s_crash_count = 0;
  s_crash_loop = false;
  s_rotation = 0;
  s_time_last = 0;
  s_pair_code[0] = 0;
}

bool pb_nvs_ok() { return s_nvs_ok; }
uint32_t pb_session() { return pb_rtc.session; }

std::string pb_mac_pretty() {
  uint8_t mac[6] = {};
  esp_read_mac(mac, ESP_MAC_WIFI_STA);
  char buf[18];
  std::snprintf(buf, sizeof(buf), "%02X:%02X:%02X:%02X:%02X:%02X", mac[0], mac[1], mac[2], mac[3], mac[4], mac[5]);
  return std::string(buf);
}

std::string pb_mac_suffix() {
  uint8_t mac[6] = {};
  esp_read_mac(mac, ESP_MAC_WIFI_STA);
  char buf[7];
  std::snprintf(buf, sizeof(buf), "%02x%02x%02x", mac[3], mac[4], mac[5]);
  return std::string(buf);
}

const char *pb_reset_reason() {
  switch (esp_reset_reason()) {
    case ESP_RST_POWERON:
      return "power on";
    case ESP_RST_EXT:
      return "external reset";
    case ESP_RST_SW:
      return "software restart";
    case ESP_RST_PANIC:
      return "panic";
    case ESP_RST_INT_WDT:
      return "interrupt watchdog";
    case ESP_RST_TASK_WDT:
      return "task watchdog";
    case ESP_RST_WDT:
      return "watchdog";
    case ESP_RST_DEEPSLEEP:
      return "deep sleep wake";
    case ESP_RST_BROWNOUT:
      return "brownout";
    case ESP_RST_SDIO:
      return "sdio";
    default:
      return "unknown";
  }
}

bool pb_power_on_boot() { return reset_kind_from_esp(esp_reset_reason()) == PB_RESET_POWER_ON; }

bool pb_crash_loop_active() { return s_crash_loop; }

void pb_note_boot() {
  const char *reason = pb_reset_reason();
  ESP_LOGI(TAG, "reset reason: %s", reason);
  // A deep-sleep wake repeats the same reason and would fill the ring; every
  // other boot reports its reset reason to the device editor (ADR 0171).
  if (std::strcmp(reason, "deep sleep wake") != 0) {
    pb_log(std::strcmp(reason, "power on") == 0 ? "info" : "warn", std::string("reset: ") + reason);
  }
  const size_t internal = heap_caps_get_free_size(MALLOC_CAP_INTERNAL);
  const size_t psram = heap_caps_get_free_size(MALLOC_CAP_SPIRAM);
  ESP_LOGI(TAG, "free memory: %u KiB internal, %u KiB PSRAM", static_cast<unsigned>(internal / 1024),
           static_cast<unsigned>(psram / 1024));
}

bool pb_clock_valid() {
  struct timeval tv;
  gettimeofday(&tv, nullptr);
  return tv.tv_sec >= PB_CLOCK_MIN;
}

void pb_set_clock(int64_t epoch) {
  if (epoch < PB_CLOCK_MIN) {
    return;
  }
  struct timeval tv;
  tv.tv_sec = static_cast<time_t>(epoch);
  tv.tv_usec = 0;
  settimeofday(&tv, nullptr);
}

bool pb_needs_clock(const std::string &base) { return base.rfind("https://", 0) == 0; }

bool pb_clock_ready(const std::string &base) { return !pb_needs_clock(base) || pb_clock_valid(); }

void pb_log(const std::string &level, const std::string &message) {
  PbLock lock;
  uint8_t lvl = PB_LOG_INFO;
  if (level == "warn" || level == "warning") {
    lvl = PB_LOG_WARN;
  } else if (level == "error") {
    lvl = PB_LOG_ERROR;
  }
  if (pb_rtc.log_seq == 0) {
    pb_rtc.log_seq = pb_clock_valid() ? static_cast<uint32_t>(::time(nullptr))
                                      : (esp_random() & 0x3fffffffU) + 1U;
  }
  pb_rtc.log_seq++;
  PbLogLine &line = pb_rtc.log_lines[pb_rtc.log_head];
  line.id = pb_rtc.log_seq;
  line.time = pb_clock_valid() ? static_cast<uint32_t>(::time(nullptr)) : 0;
  line.level = lvl;
  std::strncpy(line.message, message.c_str(), sizeof(line.message) - 1);
  line.message[sizeof(line.message) - 1] = 0;
  pb_rtc.log_head = static_cast<uint8_t>((pb_rtc.log_head + 1) % PB_LOG_LINES);
  if (pb_rtc.log_count < PB_LOG_LINES) {
    pb_rtc.log_count++;
  }
}

void pb_note_for_next_wake(const std::string &message) { pb_log("warn", message); }

void pb_time(const char *step) {
  PbLock lock;
  const uint32_t now = pb_millis();
  const uint32_t delta = s_time_last == 0 ? 0 : now - s_time_last;
  std::string msg = str_sprintf("timing %s: %lu ms (+%lu)", step, static_cast<unsigned long>(now),
                                static_cast<unsigned long>(delta));
  ESP_LOGI(TAG, "%s", msg.c_str());
  pb_log("info", msg);
  s_time_last = now;
}

// A part line reports the same absolute time and its own duration, without
// moving the boundary between the top-level timing lines.
void pb_time_part(const char *step, uint32_t start_ms) {
  PbLock lock;
  const uint32_t now = pb_millis();
  const uint32_t elapsed = now - start_ms;
  std::string msg = str_sprintf("timing %s: %lu ms (+%lu)", step, static_cast<unsigned long>(now),
                                static_cast<unsigned long>(elapsed));
  ESP_LOGI(TAG, "%s", msg.c_str());
  pb_log("info", msg);
}

void pb_note_awake_end() {
  PbLock lock;
  pb_rtc.last_awake_ms = pb_millis();
  ESP_LOGI(TAG, "awake %lu ms", static_cast<unsigned long>(pb_rtc.last_awake_ms));
}

std::vector<PbLogEntry> pb_log_entries() {
  PbLock lock;
  std::vector<PbLogEntry> out;
  out.reserve(pb_rtc.log_count);
  for (size_t i = 0; i < pb_rtc.log_count; i++) {
    const size_t index = (pb_rtc.log_head + PB_LOG_LINES - 1 - i) % PB_LOG_LINES;
    const PbLogLine &line = pb_rtc.log_lines[index];
    PbLogEntry entry;
    entry.id = line.id;
    entry.time = line.time;
    entry.level = line.level;
    entry.message.assign(line.message);
    out.push_back(entry);
  }
  return out;
}

bool pb_has_events() {
  PbLock lock;
  return pb_rtc.event_queue[0] != 0;
}

void pb_button(const std::string &role, uint32_t hold_ms) {
  PbLock lock;
  pb_rtc.event_seq++;
  if (!pb_queue_event("{\"id\":" + std::to_string(pb_rtc.event_seq) + ",\"type\":\"button\",\"button\":" +
                      pb_json_string(role) + ",\"hold_ms\":" + std::to_string(hold_ms) + "}")) {
    pb_note_for_next_wake("event queue full");
  }
}

bool pb_touch_event(int x, int y) {
  PbLock lock;
  pb_rtc.event_seq++;
  const bool queued =
      pb_queue_event(str_sprintf("{\"id\":%lu,\"type\":\"touch\",\"x\":%d,\"y\":%d}",
                                 static_cast<unsigned long>(pb_rtc.event_seq), x, y));
  if (!queued) {
    pb_note_for_next_wake("event queue full");
  }
  return queued;
}

bool pb_swipe_event(const std::string &direction) {
  PbLock lock;
  pb_rtc.event_seq++;
  const bool queued = pb_queue_event(str_sprintf("{\"id\":%lu,\"direction\":\"%s\"}",
                                                 static_cast<unsigned long>(pb_rtc.event_seq), direction.c_str()));
  if (!queued) {
    pb_note_for_next_wake("event queue full");
  }
  return queued;
}

void pb_set_rotation(int deg) {
  deg = ((deg % 360) + 360) % 360;
  switch (deg) {
    case 0:
    case 90:
    case 180:
    case 270:
      s_rotation = deg;
      break;
    default:
      s_rotation = 0;
  }
  pb_rtc.rotation = s_rotation;
}

int pb_get_rotation() { return s_rotation; }

bool pb_unchanged(const std::string &hash) { return !hash.empty() && hash == pb_rtc.shown_hash; }

void pb_remember(const std::string &hash) {
  std::strncpy(pb_rtc.shown_hash, hash.c_str(), sizeof(pb_rtc.shown_hash) - 1);
  pb_rtc.shown_hash[sizeof(pb_rtc.shown_hash) - 1] = 0;
}

void pb_clear_shown() { pb_rtc.shown_hash[0] = 0; }

std::string pb_shown_hash() { return std::string(pb_rtc.shown_hash); }

void pb_set_wake(const std::string &reason, uint32_t seconds) {
  std::strncpy(pb_rtc.next_reason, reason.c_str(), sizeof(pb_rtc.next_reason) - 1);
  pb_rtc.next_reason[sizeof(pb_rtc.next_reason) - 1] = 0;
  pb_rtc.next_s = seconds;
}

void pb_clear_wake() {
  pb_rtc.next_reason[0] = 0;
  pb_rtc.next_s = 0;
}

void pb_set_refresh_s(int seconds) { pb_rtc.refresh_s = seconds > 0 ? seconds : 600; }

uint32_t pb_sleep_seconds() {
  if (pb_rtc.next_s > 0) {
    return pb_rtc.next_s;
  }
  return pb_rtc.refresh_s > 0 ? static_cast<uint32_t>(pb_rtc.refresh_s) : 600U;
}

void pb_note_sync_failure() {
  PbLock lock;
  if (pb_rtc.sync_failures < 255) {
    pb_rtc.sync_failures++;
  }
  pb_rtc.next_s = 0;
  pb_rtc.refresh_s = static_cast<int>(pb_failed_sync_sleep_s(pb_rtc.sync_failures));
}

std::string pb_setup_reason() { return std::string(pb_rtc.setup_reason); }

void pb_set_setup_reason(const std::string &reason) {
  std::strncpy(pb_rtc.setup_reason, reason.c_str(), sizeof(pb_rtc.setup_reason) - 1);
  pb_rtc.setup_reason[sizeof(pb_rtc.setup_reason) - 1] = 0;
}

bool pb_setup_slow() { return pb_rtc.setup_slow != 0; }

void pb_set_setup_slow(bool slow) { pb_rtc.setup_slow = slow ? 1 : 0; }

bool pb_setup_shown_matches(const std::string &text) {
  const uint32_t hash = pb_hash_text(text);
  return pb_rtc.setup_shown_hash != 0 && pb_rtc.setup_shown_hash == hash;
}

void pb_set_setup_shown(const std::string &text) {
  pb_rtc.setup_shown_hash = text.empty() ? 0 : pb_hash_text(text);
}

void pb_clear_setup_shown() { pb_rtc.setup_shown_hash = 0; }

void pb_clear_setup() {
  pb_rtc.setup_reason[0] = 0;
  pb_rtc.setup_slow = 0;
  pb_rtc.setup_shown_hash = 0;
}

void pb_set_pair_code(const std::string &code) {
  PbLock lock;
  std::strncpy(s_pair_code, code.c_str(), sizeof(s_pair_code) - 1);
  s_pair_code[sizeof(s_pair_code) - 1] = 0;
}

std::string pb_pair_code() {
  PbLock lock;
  return std::string(s_pair_code);
}

std::string pb_take_reason(const std::string &fallback) {
  if (!pb_rtc.next_reason[0]) {
    return fallback;
  }
  std::string reason(pb_rtc.next_reason);
  pb_rtc.next_reason[0] = 0;
  pb_rtc.next_s = 0;
  return reason;
}

std::string pb_json_string(const std::string &s) {
  std::string out = "\"";
  for (char c : s) {
    switch (c) {
      case '"':
        out += "\\\"";
        break;
      case '\\':
        out += "\\\\";
        break;
      case '\n':
        out += "\\n";
        break;
      case '\r':
        out += "\\r";
        break;
      case '\t':
        out += "\\t";
        break;
      default:
        if (static_cast<unsigned char>(c) < 0x20) {
          out += ' ';
        } else {
          out += c;
        }
    }
  }
  return out + "\"";
}

std::string pb_sync_body(const std::string &firmware, const std::string &hardware, const std::string &reason,
                         int rssi, const PbBattery &battery, const PbReadings &readings, const std::string &power,
                         bool partial, bool buffer) {
  PbLock lock;
  std::string b = "{\"firmware\":" + pb_json_string(firmware) + ",\"hardware\":" + pb_json_string(hardware) +
                  ",\"family\":" + pb_json_string(PB_FIRMWARE_FAMILY) + ",\"reason\":" + pb_json_string(reason) +
                  ",\"shown\":" + pb_json_string(pb_rtc.shown_hash) +
                  ",\"session\":" + std::to_string(pb_rtc.session);
  // The wake that follows a deep sleep reports how long the previous phase
  // was awake (issue #995). Paperboy writes it to the wake that started that
  // phase, so a resync does not split it.
  if (pb_rtc.last_awake_ms > 0) {
    b += ",\"awake_ms\":" + std::to_string(pb_rtc.last_awake_ms);
  }

  b += ",\"events\":[";
  std::string swipes;
  bool first_event = true;
  for (const char *p = pb_rtc.event_queue; p != nullptr && *p;) {
    const char *end = std::strchr(p, '}');
    if (end == nullptr) {
      break;
    }
    const size_t len = static_cast<size_t>(end - p) + 1;
    const std::string event(p, len);
    if (event.find("\"direction\":") != std::string::npos) {
      if (!swipes.empty()) {
        swipes += ',';
      }
      swipes += event;
    } else {
      if (!first_event) {
        b += ',';
      }
      first_event = false;
      b += event;
    }
    p = end + 1;
    if (*p == ',') {
      p++;
    }
  }
  b += "]";
  if (!swipes.empty()) {
    b += ",\"swipes\":[" + swipes + "]";
  }

  // A press that arrives while the request is in flight gets a higher ID and
  // must survive the answer (issue #136).
  pb_rtc.event_sent = pb_rtc.event_seq;

  if (battery.has_volts && battery.volts > 0) {
    b += str_sprintf(",\"battery\":{\"volts\":%.3f", static_cast<double>(battery.volts));
    if (battery.has_percent && std::isfinite(battery.percent)) {
      b += str_sprintf(",\"percent\":%.0f", static_cast<double>(battery.percent));
    }
    if (battery.has_mah && std::isfinite(battery.mah)) {
      b += str_sprintf(",\"mah\":%.1f", static_cast<double>(battery.mah));
    }
    if (battery.has_ma && std::isfinite(battery.ma)) {
      b += str_sprintf(",\"ma\":%.1f", static_cast<double>(battery.ma));
    }
    if (battery.charging >= 0) {
      b += std::string(",\"charging\":") + (battery.charging ? "true" : "false");
    }
    b += "}";
  }

  b += ",\"readings\":[";
  bool first_reading = true;
  for (const auto &reading : readings) {
    if (!std::isfinite(reading.second)) {
      continue;
    }
    if (!first_reading) {
      b += ',';
    }
    first_reading = false;
    b += "{\"name\":" + pb_json_string(reading.first) +
         str_sprintf(",\"value\":%.3f}", static_cast<double>(reading.second));
  }
  b += "]";
  b += str_sprintf(",\"rssi\":%d", rssi);
  if (!power.empty()) {
    b += ",\"power\":" + pb_json_string(power);
  }
  if (partial) {
    b += std::string(",\"partial\":true,\"buffer\":") + (buffer ? "true" : "false");
  }

  b += ",\"log\":[";
  // The ring holds the newest lines; the body carries what Paperboy has not
  // confirmed yet, in the order they were written. pb_log_queued keeps the
  // highest ID, so a line written while the request is in flight survives.
  pb_rtc.log_queued = pb_rtc.log_seq;
  const size_t first = (pb_rtc.log_head + PB_LOG_LINES - pb_rtc.log_count) % PB_LOG_LINES;
  bool first_line = true;
  for (size_t i = 0; i < pb_rtc.log_count; i++) {
    const PbLogLine &line = pb_rtc.log_lines[(first + i) % PB_LOG_LINES];
    if (line.id <= pb_rtc.log_sent) {
      continue;
    }
    b += first_line ? "" : ",";
    first_line = false;
    b += std::string("{\"id\":") + std::to_string(line.id) + ",\"time\":" + std::to_string(line.time) +
         ",\"level\":" + pb_json_string(pb_log_level_name(line.level)) +
         ",\"message\":" + pb_json_string(line.message) + ",\"source\":\"firmware\"}";
  }
  b += "]}";
  return b;
}

void pb_sync_done() {
  {
    PbLock lock;
    pb_events_drop_sent();
    pb_rtc.log_sent = pb_rtc.log_queued;
    pb_rtc.sync_failures = 0;
  }
  crash_count_clear();
}

bool pb_parse_register(const std::string &body, std::string &key, std::string &pair_code) {
  key.clear();
  pair_code.clear();
  cJSON *root = cJSON_Parse(body.c_str());
  if (root == nullptr) {
    return false;
  }
  cJSON *k = cJSON_GetObjectItemCaseSensitive(root, "key");
  if (cJSON_IsString(k) && k->valuestring != nullptr) {
    key = k->valuestring;
  }
  cJSON *c = cJSON_GetObjectItemCaseSensitive(root, "code");
  if (cJSON_IsString(c) && c->valuestring != nullptr) {
    pair_code = c->valuestring;
  }
  cJSON_Delete(root);
  return true;
}

bool pb_parse_sync_answer(const std::string &body, PbSyncAnswer &out) {
  out = PbSyncAnswer();
  cJSON *root = cJSON_Parse(body.c_str());
  if (root == nullptr || !cJSON_IsObject(root)) {
    if (root != nullptr) {
      cJSON_Delete(root);
    }
    return false;
  }

  cJSON *image = cJSON_GetObjectItemCaseSensitive(root, "image");
  if (cJSON_IsObject(image)) {
    cJSON *path = cJSON_GetObjectItemCaseSensitive(image, "path");
    cJSON *hash = cJSON_GetObjectItemCaseSensitive(image, "hash");
    if (cJSON_IsString(path) && path->valuestring != nullptr) {
      out.image_path = path->valuestring;
    }
    if (cJSON_IsString(hash) && hash->valuestring != nullptr) {
      out.image_hash = hash->valuestring;
    }
    cJSON *mode = cJSON_GetObjectItemCaseSensitive(image, "mode");
    if (cJSON_IsString(mode) && mode->valuestring != nullptr) {
      out.image_mode = mode->valuestring;
    }
  }

  cJSON *text = cJSON_GetObjectItemCaseSensitive(root, "text");
  if (cJSON_IsObject(text)) {
    out.has_text = pb_text_parse(text, out.text);
  }

  cJSON *refresh = cJSON_GetObjectItemCaseSensitive(root, "refresh_s");
  int refresh_s = cJSON_IsNumber(refresh) ? refresh->valueint : 600;
  out.refresh_s = refresh_s > 0 ? refresh_s : 600;

  cJSON *listen_s = cJSON_GetObjectItemCaseSensitive(root, "listen_s");
  out.listen_s = cJSON_IsNumber(listen_s) ? listen_s->valueint : 0;

  cJSON *sleep = cJSON_GetObjectItemCaseSensitive(root, "sleep");
  out.sleep = cJSON_IsBool(sleep) ? cJSON_IsTrue(sleep) : true;

  cJSON *beep = cJSON_GetObjectItemCaseSensitive(root, "beep");
  out.beep = cJSON_IsBool(beep) ? cJSON_IsTrue(beep) : false;
  cJSON *blink = cJSON_GetObjectItemCaseSensitive(root, "blink");
  out.blink = cJSON_IsBool(blink) ? cJSON_IsTrue(blink) : false;

  cJSON *rotation = cJSON_GetObjectItemCaseSensitive(root, "rotation");
  out.rotation = cJSON_IsNumber(rotation) ? rotation->valueint : 0;

  cJSON *settings = cJSON_GetObjectItemCaseSensitive(root, "settings");
  if (cJSON_IsObject(settings)) {
    cJSON *invert = cJSON_GetObjectItemCaseSensitive(settings, "panel_invert");
    if (cJSON_IsBool(invert)) {
      out.has_panel_invert = true;
      out.panel_invert = cJSON_IsTrue(invert);
    }
    cJSON *gray4 = cJSON_GetObjectItemCaseSensitive(settings, "panel_gray4_waveform");
    if (cJSON_IsString(gray4) && gray4->valuestring != nullptr) {
      out.panel_gray4_waveform = gray4->valuestring;
    }
    cJSON *mono = cJSON_GetObjectItemCaseSensitive(settings, "panel_mono_waveform");
    if (cJSON_IsString(mono) && mono->valuestring != nullptr) {
      out.panel_mono_waveform = mono->valuestring;
    }
    cJSON *touch_wake = cJSON_GetObjectItemCaseSensitive(settings, "touch_wake");
    if (cJSON_IsBool(touch_wake)) {
      out.has_touch_wake = true;
      out.touch_wake = cJSON_IsTrue(touch_wake);
    }
    cJSON *motion_wake = cJSON_GetObjectItemCaseSensitive(settings, "motion_wake");
    if (cJSON_IsBool(motion_wake)) {
      out.has_motion_wake = true;
      out.motion_wake = cJSON_IsTrue(motion_wake);
    }
  }

  cJSON *time = cJSON_GetObjectItemCaseSensitive(root, "time");
  out.time = cJSON_IsNumber(time) ? static_cast<int64_t>(time->valuedouble) : 0;

  cJSON *fw = cJSON_GetObjectItemCaseSensitive(root, "firmware");
  if (cJSON_IsObject(fw)) {
    cJSON *version = cJSON_GetObjectItemCaseSensitive(fw, "version");
    cJSON *path = cJSON_GetObjectItemCaseSensitive(fw, "path");
    cJSON *md5 = cJSON_GetObjectItemCaseSensitive(fw, "md5");
    cJSON *family = cJSON_GetObjectItemCaseSensitive(fw, "family");
    if (cJSON_IsString(path) && path->valuestring != nullptr) {
      out.fw_path = path->valuestring;
    }
    if (cJSON_IsString(md5) && md5->valuestring != nullptr) {
      out.fw_md5 = md5->valuestring;
    }
    if (cJSON_IsString(version) && version->valuestring != nullptr) {
      out.fw_version = version->valuestring;
    }
    if (cJSON_IsString(family) && family->valuestring != nullptr) {
      out.fw_family = family->valuestring;
    }
    cJSON *manifest = cJSON_GetObjectItemCaseSensitive(fw, "manifest");
    if (cJSON_IsObject(manifest)) {
      out.fw_manifest.present = true;
      cJSON *schema = cJSON_GetObjectItemCaseSensitive(manifest, "schema");
      if (cJSON_IsNumber(schema) && schema->valuedouble == static_cast<double>(schema->valueint)) {
        out.fw_manifest.schema = schema->valueint;
      }
      auto read_string = [&](const char *key, std::string &target) {
        cJSON *item = cJSON_GetObjectItemCaseSensitive(manifest, key);
        if (cJSON_IsString(item) && item->valuestring != nullptr) {
          target = item->valuestring;
        }
      };
      read_string("hardware", out.fw_manifest.hardware);
      read_string("family", out.fw_manifest.family);
      read_string("version", out.fw_manifest.version);
      read_string("sha256", out.fw_manifest.sha256);
      read_string("key_id", out.fw_manifest.key_id);
      read_string("signature", out.fw_manifest.signature);
    }
    out.has_firmware = !out.fw_path.empty() && !out.fw_md5.empty();
  }

  cJSON *wake = cJSON_GetObjectItemCaseSensitive(root, "wake");
  if (cJSON_IsObject(wake)) {
    cJSON *reason = cJSON_GetObjectItemCaseSensitive(wake, "reason");
    cJSON *after = cJSON_GetObjectItemCaseSensitive(wake, "after_s");
    if (cJSON_IsString(reason) && reason->valuestring != nullptr) {
      out.wake_reason = reason->valuestring;
    }
    out.wake_after_s = cJSON_IsNumber(after) ? after->valueint : 0;
    out.has_wake = !out.wake_reason.empty() && out.wake_after_s > 0;
  }

  // Parse patches strictly into a bounded list. Any malformed entry clears the
  // list so the firmware falls back to the full overlay image.
  cJSON *patches = cJSON_GetObjectItemCaseSensitive(root, "patches");
  if (patches != nullptr) {
    bool patches_ok = cJSON_IsArray(patches);
    if (patches_ok && cJSON_GetArraySize(patches) > PB_MAX_PATCHES) {
      patches_ok = false;
    }
    for (cJSON *entry = patches_ok ? patches->child : nullptr; entry != nullptr && patches_ok; entry = entry->next) {
      if (!cJSON_IsObject(entry) || out.patch_count >= PB_MAX_PATCHES) {
        patches_ok = false;
        break;
      }
      cJSON *path = cJSON_GetObjectItemCaseSensitive(entry, "path");
      cJSON *x = cJSON_GetObjectItemCaseSensitive(entry, "x");
      cJSON *y = cJSON_GetObjectItemCaseSensitive(entry, "y");
      cJSON *width = cJSON_GetObjectItemCaseSensitive(entry, "width");
      cJSON *height = cJSON_GetObjectItemCaseSensitive(entry, "height");
      auto exact_int = [](cJSON *v, int &out_value) -> bool {
        if (!cJSON_IsNumber(v) || !std::isfinite(v->valuedouble) ||
            v->valuedouble != static_cast<double>(v->valueint)) {
          return false;
        }
        out_value = v->valueint;
        return true;
      };
      int px = 0, py = 0, pw = 0, ph = 0;
      if (!cJSON_IsString(path) || path->valuestring == nullptr || path->valuestring[0] != '/' ||
          !exact_int(x, px) || !exact_int(y, py) || !exact_int(width, pw) || !exact_int(height, ph) || px < 0 ||
          py < 0 || pw <= 0 || ph <= 0) {
        patches_ok = false;
        break;
      }
      PbPatch &patch = out.patches[out.patch_count++];
      patch.path = path->valuestring;
      patch.x = px;
      patch.y = py;
      patch.width = pw;
      patch.height = ph;
    }
    if (!patches_ok) {
      for (int i = 0; i < PB_MAX_PATCHES; i++) {
        out.patches[i] = PbPatch();
      }
      out.patch_count = 0;
    }
  }

  cJSON_Delete(root);
  return true;
}

bool pb_parse_text_answer(const std::string &body, PbTextContent &out) {
  out = PbTextContent();
  cJSON *root = cJSON_Parse(body.c_str());
  if (root == nullptr) {
    return false;
  }
  const bool ok = pb_text_parse(root, out);
  cJSON_Delete(root);
  return ok;
}

bool pb_wifi_cache_get(uint8_t bssid[6], uint8_t &channel) {
  PbLock lock;
  if (!pb_rtc.wifi_fast_valid) {
    return false;
  }
  std::memcpy(bssid, pb_rtc.wifi_bssid, 6);
  channel = pb_rtc.wifi_channel;
  return true;
}

void pb_wifi_cache_set(const uint8_t bssid[6], uint8_t channel) {
  PbLock lock;
  std::memcpy(pb_rtc.wifi_bssid, bssid, 6);
  pb_rtc.wifi_channel = channel;
  pb_rtc.wifi_fast_valid = 1;
}

void pb_wifi_cache_clear() {
  PbLock lock;
  pb_rtc.wifi_fast_valid = 0;
}

bool pending_ota_read(std::string &out) {
  out.clear();
  nvs_handle_t handle;
  if (nvs_open("paperboy", NVS_READONLY, &handle) != ESP_OK) {
    return false;
  }
  size_t len = 0;
  esp_err_t err = nvs_get_str(handle, "pending_ota", nullptr, &len);
  if (err == ESP_OK && len > 0 && len < 64) {
    char buf[64] = {};
    if (nvs_get_str(handle, "pending_ota", buf, &len) == ESP_OK) {
      out = buf;
    }
  }
  nvs_close(handle);
  return !out.empty();
}

bool pending_ota_write(const std::string &version) {
  nvs_handle_t handle;
  if (nvs_open("paperboy", NVS_READWRITE, &handle) != ESP_OK) {
    return false;
  }
  esp_err_t err;
  if (version.empty()) {
    err = nvs_erase_key(handle, "pending_ota");
    if (err == ESP_ERR_NVS_NOT_FOUND) {
      err = ESP_OK;
    }
  } else {
    err = nvs_set_str(handle, "pending_ota", version.c_str());
  }
  if (err == ESP_OK) {
    err = nvs_commit(handle);
  }
  nvs_close(handle);
  return err == ESP_OK;
}

void pb_set_pending_ota(const std::string &version) { pending_ota_write(version); }

bool pb_has_pending_ota() {
  std::string version;
  return pending_ota_read(version);
}

std::string pb_pending_ota() {
  std::string version;
  pending_ota_read(version);
  return version;
}

void pb_clear_pending_ota() { pending_ota_write(""); }
