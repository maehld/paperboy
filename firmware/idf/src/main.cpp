// Paperboy Sticky ESP-IDF spike firmware (issue #754).
// Not production firmware: Wi-Fi/URL/key provisioning is serial-only and the
// setup flow is deliberately minimal.
#include <atomic>
#include <cmath>
#include <cstdio>
#include <cstring>
#include <string>

#include <esp_heap_caps.h>
#include <esp_log.h>
#include <esp_ota_ops.h>
#include <esp_system.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>

#include "board.h"
#include "display.h"
#include "net.h"
#include "ota.h"
#include "proto.h"
#include "provision.h"
#include "sensors.h"
#include "touch.h"
#include "version.h"

namespace {

constexpr const char *TAG = "paperboy";
constexpr size_t DOWNLOAD_BUF_SIZE = 512 * 1024;

// State of the current wake / cycle.
std::string g_wake_reason = "powercycle";
[[maybe_unused]] bool g_setup_mode = false;
bool g_busy = false;
int g_listen_s = 0;
bool g_stay_awake = false;
bool g_beep_pending = false;
bool g_blink_pending = false;
std::string g_image_path;
std::string g_image_hash;
std::string g_fw_version_offer;
std::string g_fw_path;
std::string g_fw_md5;
std::string g_diag_shown;
std::string g_setup_detail;
std::string g_pair_code;
uint8_t *g_download_buf = nullptr;
std::atomic<bool> g_input_enabled {false};
std::atomic<bool> g_pending_button {false};
std::atomic<bool> g_pending_touch {false};
[[maybe_unused]] TaskHandle_t g_input_task = nullptr;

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
};

std::string pb_base(const std::string &url) {
  std::string s = url;
  while (!s.empty() && (s.back() == '/' || s.back() == ' ')) {
    s.pop_back();
  }
  return s;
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

bool poll_inputs(bool allow_events) {
  bool queued = false;
  if (g_pending_button.exchange(false)) {
    if (allow_events) {
      g_wake_reason = "button";
      queued = true;
    }
  }
  if (g_pending_touch.exchange(false)) {
    if (allow_events) {
      if (g_wake_reason != "button") {
        g_wake_reason = "touch";
      }
      queued = true;
    }
  }
  return queued;
}

void show_diagnostic(const std::string &text) {
  if (!display_ready()) {
    return;
  }
  if (text == g_diag_shown) {
    return;
  }
  if (display_show_text(text)) {
    g_diag_shown = text;
  } else {
    g_diag_shown.clear();
  }
}

std::string setup_text(const std::string &detail, const Provision &p, const std::string &base, const std::string &mac) {
  std::string t = "PAPERBOY SETUP IDF SPIKE V";
  t += PAPERBOY_FW_VERSION;
  t += "\n\n";
  if (!detail.empty()) {
    t += detail;
    t += "\n\n";
  }
  t += "WIFI: " + (p.wifi_ssid.empty() ? std::string("(NOT SET)") : p.wifi_ssid) + "\n";
  t += "URL: " + (base.empty() ? std::string("(NOT SET)") : base) + "\n";
  t += "MAC: " + mac + "\n\n";
  t += "SERIAL 115200 UART0:\n";
  t += " WIFI <SSID> <PASSWORD>\n";
  t += " URL <PAPERBOY-URL>\n";
  t += " SHOW\n CLEAR\n";
  return t;
}

bool wait_setup_slice(uint32_t ms) {
  // Returns true when a serial command changed the provisioning.
  const uint32_t start = pb_millis();
  while (pb_millis() - start < ms) {
    if (provision_poll()) {
      return true;
    }
    const uint32_t elapsed = pb_millis() - start;
    const uint32_t left = elapsed < ms ? ms - elapsed : 0;
    vTaskDelay(pdMS_TO_TICKS(left < 20 ? left : 20));
  }
  return provision_poll();
}

[[maybe_unused]] void run_setup_missing(const std::string &mac) {
  for (;;) {
    provision_poll();
    Provision p = provision_get();
    const std::string base = pb_base(p.url);
    if (!p.wifi_ssid.empty() && !base.empty()) {
      return;
    }
    std::string detail;
    if (p.wifi_ssid.empty() && base.empty()) {
      detail = "WIFI AND PAPERBOY URL MISSING";
    } else if (p.wifi_ssid.empty()) {
      detail = "WIFI NOT CONFIGURED";
    } else {
      detail = "PAPERBOY URL NOT CONFIGURED";
    }
    show_diagnostic(setup_text(detail, p, base, mac));
    wait_setup_slice(100);
  }
}

bool ensure_clock(const std::string &base, const std::string &mac) {
  if (!pb_needs_clock(base) || pb_clock_valid()) {
    return true;
  }
  for (;;) {
    provision_poll();
    Provision p = provision_get();
    if (p.wifi_ssid.empty() || pb_base(p.url) != base) {
      return false;
    }
    if (!net_connected()) {
      return false;
    }
    show_diagnostic(setup_text("NO CLOCK FOR HTTPS\nCHECK NTP OR USE HTTP://", p, base, mac));
    if (net_wait_for_clock(base, 10000)) {
      return true;
    }
    if (wait_setup_slice(5000)) {
      return false;
    }
  }
}

[[maybe_unused]] bool register_until_key(const std::string &base, Provision &prov, const std::string &mac, std::string &detail) {
  uint32_t next_try = detail.empty() ? pb_millis() : pb_millis() + 15000;
  for (;;) {
    provision_poll();
    Provision p = provision_get();
    const std::string b = pb_base(p.url);
    if (p.wifi_ssid.empty() || b.empty() || b != base || p.wifi_ssid != prov.wifi_ssid ||
        p.wifi_pass != prov.wifi_pass) {
      return false;
    }
    if (!net_connected()) {
      return false;
    }
    if (!p.key.empty()) {
      return true;
    }
    if (pb_needs_clock(b) && !pb_clock_valid()) {
      if (!ensure_clock(b, mac)) {
        return false;
      }
    }
    if (!detail.empty()) {
      show_diagnostic(setup_text(detail, p, b, mac));
    }
    if (pb_millis() < next_try) {
      const uint32_t left = next_try - pb_millis();
      if (wait_setup_slice(left < 100 ? left : 100)) {
        return false;
      }
      continue;
    }

    std::string key;
    std::string code;
    int status = 0;
    const RegisterResult result = net_register(b, mac, pb_session(), key, code, status);
    if (result == RegisterResult::Registered && !key.empty()) {
      provision_set_key(key);
      g_pair_code.clear();
      g_setup_detail.clear();
      g_diag_shown.clear();
      ESP_LOGI(TAG, "registered with Paperboy");
      return true;
    }
    if (result == RegisterResult::Pairing) {
      g_pair_code = code;
      detail = "PAIRING CODE\n" + code + "\nENTER IT IN THE DEVICE EDITOR";
      ESP_LOGW(TAG, "registration refused: HTTP 403, pairing code %s", code.c_str());
    } else if (result == RegisterResult::Unknown) {
      detail = "PAPERBOY DOES NOT KNOW THIS DISPLAY\nCLAIM IT IN THE DEVICES TAB";
      ESP_LOGW(TAG, "registration refused: HTTP 403, unknown display");
    } else {
      detail = "SERVER UNREACHABLE " + (status > 0 ? std::string("HTTP ") + std::to_string(status) : "NO RESPONSE");
      pb_note_for_next_wake("registration request failed");
      ESP_LOGW(TAG, "registration request failed");
    }
    g_setup_detail = detail;
    show_diagnostic(setup_text(detail, p, b, mac));
    next_try = pb_millis() + 15000;
    while (pb_millis() < next_try) {
      const uint32_t left = next_try - pb_millis();
      if (wait_setup_slice(left < 100 ? left : 100)) {
        return false;
      }
    }
  }
}

void signal_alerts() {
  if (g_beep_pending) {
    g_beep_pending = false;
    board_beep();
  }
  if (g_blink_pending) {
    // The Sticky has no user LED in this firmware.
    g_blink_pending = false;
  }
}

bool allocate_download_buffer() {
  if (g_download_buf != nullptr) {
    return true;
  }
  g_download_buf = static_cast<uint8_t *>(heap_caps_malloc(DOWNLOAD_BUF_SIZE, MALLOC_CAP_SPIRAM | MALLOC_CAP_8BIT));
  return g_download_buf != nullptr;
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
                                        readings, power);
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
  g_listen_s = ans.listen_s;
  g_stay_awake = !ans.sleep;
  g_beep_pending = ans.beep;
  g_blink_pending = ans.blink;
  pb_set_refresh_s(ans.refresh_s);
  pb_set_rotation(ans.rotation);
  pb_set_clock(ans.time);
  if (ans.has_firmware) {
    g_fw_version_offer = ans.fw_version;
    g_fw_path = ans.fw_path;
    g_fw_md5 = ans.fw_md5;
  } else {
    g_fw_version_offer.clear();
    g_fw_path.clear();
    g_fw_md5.clear();
  }
  if (ans.has_wake) {
    pb_set_wake(ans.wake_reason, static_cast<uint32_t>(ans.wake_after_s));
  } else {
    pb_clear_wake();
  }
  pb_sync_done();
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
  g_busy = true;
  g_image_path.clear();
  g_image_hash.clear();
  g_beep_pending = false;
  g_blink_pending = false;
  g_fw_path.clear();
  g_fw_md5.clear();
  g_fw_version_offer.clear();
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
      g_pair_code.clear();
      result = do_sync_attempts(base);
    } else {
      result = 0;
      need_setup = true;
      if (reg == RegisterResult::Pairing) {
        g_pair_code = code;
        g_setup_detail = "PAIRING CODE\n" + code + "\nENTER IT IN THE DEVICE EDITOR";
      } else if (reg == RegisterResult::Unknown) {
        g_setup_detail = "PAPERBOY DOES NOT KNOW THIS DISPLAY\nCLAIM IT IN THE DEVICES TAB";
      } else {
        g_setup_detail = "SERVER UNREACHABLE " + (status > 0 ? std::string("HTTP ") + std::to_string(status) : "NO RESPONSE");
      }
    }
  }
  if (need_setup) {
    pb_time("sync");
    g_busy = false;
    return CycleOutcome::NeedSetup;
  }
  pb_time("sync");
  if (result != 1) {
    g_busy = false;
    return CycleOutcome::SleepNow;
  }

  if (!g_fw_path.empty() && !g_fw_md5.empty()) {
    ESP_LOGI(TAG, "firmware update %s -> %s", PAPERBOY_FW_VERSION, g_fw_version_offer.c_str());
    const bool ok = ota_install(base, g_fw_version_offer, g_fw_path, g_fw_md5);
    if (!ok) {
      // The next sync reports the failure; repaint the page over the update
      // screen on this wake and keep going.
      g_fw_path.clear();
      g_fw_md5.clear();
      g_fw_version_offer.clear();
    }
  }

  if (pb_unchanged(g_image_hash)) {
    ESP_LOGI(TAG, "content unchanged, not repainting");
    pb_time("unchanged");
    g_busy = false;
    g_diag_shown.clear();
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
    g_busy = false;
    return CycleOutcome::SleepNow;
  }
  size_t len = 0;
  int status = 0;
  const ImageResult ir =
      net_download_image(base, g_image_path, provision_get().key, g_download_buf, DOWNLOAD_BUF_SIZE, len, status);
  if (ir != ImageResult::Ok) {
    if (ir == ImageResult::TooLarge) {
      pb_note_for_next_wake("page not paintable: " + g_image_path);
      ESP_LOGE(TAG, "page is too large for the image buffer");
    } else {
      pb_note_for_next_wake("image download failed: " + g_image_path);
      ESP_LOGE(TAG, "image download failed (HTTP %d)", status);
    }
    g_busy = false;
    return CycleOutcome::SleepNow;
  }

  // The page image is in page orientation; the panel buffer follows the
  // compiled 180 degree mounting plus the server rotation.
  const int total_rotation = (BOARD_COMPILED_ROTATION + pb_get_rotation()) % 360;
  const DecodeResult decode = PAPERBOY_FRAME_RAW ? display_decode_raw(g_download_buf, len, total_rotation)
                                                 : display_decode_qoi(g_download_buf, len, total_rotation);
  if (decode == DecodeResult::NotQoi) {
    pb_note_for_next_wake("page not paintable: " + g_image_path);
    ESP_LOGE(TAG, "page is not a complete QOI image");
    g_busy = false;
    return CycleOutcome::SleepNow;
  }
  if (decode == DecodeResult::DoesNotFit) {
    pb_note_for_next_wake("page does not fit the rotated display; check rotation");
    ESP_LOGE(TAG, "page size does not fit the rotated display");
    g_busy = false;
    return CycleOutcome::SleepNow;
  }
  // The spike timing boundary for "image" includes download, decode and
  // rotation into the panel buffer (not the panel refresh).
  pb_time("image");

  if (!display_paint_panel()) {
    pb_note_for_next_wake("panel refresh failed");
    ESP_LOGE(TAG, "panel refresh failed");
    g_busy = false;
    return CycleOutcome::SleepNow;
  }
  pb_time("paint");
  pb_remember(g_image_hash);
  g_diag_shown.clear();
  g_busy = false;
  signal_alerts();
  poll_inputs(true);
  if (pb_has_events()) {
    return CycleOutcome::Resync;
  }
  return CycleOutcome::Done;
}

WaitOutcome wait_window(uint32_t ms, bool check_wifi) {
  const uint32_t start = pb_millis();
  while (pb_millis() - start < ms) {
    if (provision_poll()) {
      return WaitOutcome::Restart;
    }
    if (check_wifi && !net_connected()) {
      return WaitOutcome::Restart;
    }
    if (poll_inputs(true)) {
      return WaitOutcome::Resync;
    }
    const uint32_t elapsed = pb_millis() - start;
    const uint32_t left = elapsed < ms ? ms - elapsed : 0;
    vTaskDelay(pdMS_TO_TICKS(left < 20 ? left : 20));
  }
  if (check_wifi && !net_connected()) {
    return WaitOutcome::Restart;
  }
  if (provision_poll()) {
    return WaitOutcome::Restart;
  }
  if (poll_inputs(true)) {
    return WaitOutcome::Resync;
  }
  return WaitOutcome::Timeout;
}

[[maybe_unused]] WaitOutcome wait_after_paint() {
  poll_inputs(true);
  if (pb_has_events()) {
    vTaskDelay(pdMS_TO_TICKS(150));
    poll_inputs(true);
    return WaitOutcome::Resync;
  }
  if (g_listen_s > 0) {
    const WaitOutcome w = wait_window(static_cast<uint32_t>(g_listen_s) * 1000U, g_stay_awake);
    if (w != WaitOutcome::Timeout) {
      return w;
    }
  }
  if (g_stay_awake) {
    const WaitOutcome w = wait_window(pb_sleep_seconds() * 1000U, true);
    if (w != WaitOutcome::Timeout) {
      return w;
    }
    return WaitOutcome::Timer;
  }
  display_sleep();
  board_enter_deep_sleep(pb_sleep_seconds());
}

}  // namespace

extern "C" void app_main() {
#if PAPERBOY_SPIKE_BROKEN_OTA
  // Deliberately broken OTA image: fail before the health check and before
  // esp_ota_mark_app_valid_cancel_rollback() so the bootloader rolls back.
  ESP_LOGE(TAG, "SPIKE broken OTA image %s: failing before self-confirm", PAPERBOY_FW_VERSION);
  vTaskDelay(pdMS_TO_TICKS(100));
  const esp_err_t rollback_err = esp_ota_mark_app_invalid_rollback_and_reboot();
  ESP_LOGE(TAG, "esp_ota_mark_app_invalid_rollback_and_reboot returned: %s", esp_err_to_name(rollback_err));
  abort();
#endif

  board_init();

  pb_init();
  provision_init();
  const bool display_ok = display_init();
  sensors_init();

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
#else
  touch_init();
  net_init();

  const bool healthy = display_ok && pb_nvs_ok();
  ota_boot_check(healthy, PAPERBOY_FW_VERSION);
  pb_note_boot();
  pb_time("boot");

  if (!display_ok) {
    ESP_LOGE(TAG, "panel init failed; continuing without display");
  }

  g_wake_reason = board_wake_reason();
  const std::string mac = pb_mac_pretty();
  {
    const Provision p = provision_get();
    const bool enable_inputs = !p.wifi_ssid.empty() && !pb_base(p.url).empty() && !p.key.empty();
    touch_set_enabled(enable_inputs);
    g_input_enabled.store(enable_inputs);
    xTaskCreate(input_task, "input", 6144, nullptr, 5, &g_input_task);
  }

  for (;;) {
    provision_poll();
    Provision prov = provision_get();
    std::string base = pb_base(prov.url);

    if (prov.wifi_ssid.empty() || base.empty()) {
      g_setup_mode = true;
      set_input_enabled(false);
      run_setup_missing(mac);
      continue;
    }

    bool config_changed = false;
    if (!net_connected()) {
      uint32_t next_try = 0;
      bool noted = false;
      for (;;) {
        provision_poll();
        Provision p = provision_get();
        const std::string b = pb_base(p.url);
        if (p.wifi_ssid.empty() || b.empty() || p.wifi_ssid != prov.wifi_ssid || p.wifi_pass != prov.wifi_pass ||
            b != base) {
          config_changed = true;
          break;
        }
        if (net_connected()) {
          break;
        }
        const uint32_t now = pb_millis();
        if (now >= next_try) {
          show_diagnostic(setup_text("CONNECTING TO WIFI...", p, base, mac));
          if (net_connect(p, true, 15000)) {
            g_diag_shown.clear();
            break;
          }
          if (!noted) {
            pb_note_for_next_wake("no Wi-Fi connection");
            ESP_LOGW(TAG, "no Wi-Fi connection");
            noted = true;
          }
          show_diagnostic(setup_text("NO WIFI CONNECTION\nRETRYING EVERY 5 S", p, base, mac));
          next_try = pb_millis() + 5000;
        }
        const uint32_t left = next_try > now ? next_try - now : 100;
        if (wait_setup_slice(left < 100 ? left : 100)) {
          config_changed = true;
          break;
        }
      }
    }
    if (config_changed) {
      g_setup_mode = true;
      set_input_enabled(false);
      continue;
    }
    if (!net_connected()) {
      g_setup_mode = true;
      set_input_enabled(false);
      continue;
    }

    prov = provision_get();
    base = pb_base(prov.url);
    if (!ensure_clock(base, mac)) {
      g_setup_mode = true;
      set_input_enabled(false);
      continue;
    }

    if (provision_get().key.empty()) {
      g_setup_mode = true;
      set_input_enabled(false);
      std::string detail = g_setup_detail;
      prov = provision_get();
      base = pb_base(prov.url);
      if (!register_until_key(base, prov, mac, detail)) {
        g_setup_mode = true;
        set_input_enabled(false);
        continue;
      }
      prov = provision_get();
      base = pb_base(prov.url);
    }

    g_setup_mode = false;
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
        g_setup_mode = true;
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
          const WaitOutcome w = wait_window(pb_sleep_seconds() * 1000U, true);
          if (w == WaitOutcome::Restart) {
            break;
          }
          if (w == WaitOutcome::Resync) {
            continue;
          }
          // Timeout or Timer: stay awake and sync again as a timer wake.
          g_wake_reason = pb_take_reason("timer");
          pb_time("wifi");
          continue;
        }
        display_sleep();
        board_enter_deep_sleep(pb_sleep_seconds());
      }
      // CycleOutcome::Done
      const WaitOutcome w = wait_after_paint();
      if (w == WaitOutcome::Restart) {
        break;
      }
      if (w == WaitOutcome::Resync) {
        continue;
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
