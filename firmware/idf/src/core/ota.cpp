#include "ota.h"

#include <algorithm>
#include <cctype>
#include <cstdio>
#include <cstring>

#include <esp_crt_bundle.h>
#include <esp_http_client.h>
#include <esp_log.h>
#include <esp_ota_ops.h>
#include <esp_partition.h>
#include <esp_system.h>
#include <freertos/FreeRTOS.h>
#include <freertos/task.h>
#include <mbedtls/md5.h>
#include <mbedtls/sha256.h>

#include "board.h"
#include "display.h"
#include "ota_confirm.h"
#include "ota_manifest.h"
#include "proto.h"
#include "version.h"

namespace {

constexpr const char *TAG = "ota";

// The download chunk lives in BSS instead of the main task stack (the Ed25519
// manifest verification already needs a deep chain; see sdkconfig.defaults).
uint8_t g_ota_download_chunk[2048];

PbOtaConfirmState g_confirm = {false, 0};
std::string g_confirm_version;

std::string lower_hex(const unsigned char *data, size_t len) {
  static const char *digits = "0123456789abcdef";
  std::string out;
  out.reserve(len * 2);
  for (size_t i = 0; i < len; i++) {
    out += digits[(data[i] >> 4) & 0x0f];
    out += digits[data[i] & 0x0f];
  }
  return out;
}

std::string normalize_md5(std::string text) {
  std::string out;
  for (char c : text) {
    if (std::isspace(static_cast<unsigned char>(c))) {
      continue;
    }
    out += static_cast<char>(std::tolower(static_cast<unsigned char>(c)));
  }
  return out;
}

bool fail_update(const std::string &version, const std::string &why) {
  ESP_LOGE(TAG, "firmware update to %s failed: %s", version.c_str(), why.c_str());
  pb_note_for_next_wake("firmware update to " + version + " failed");
  return false;
}

void confirm_image(const std::string &version, const char *log_message, const char *pb_level,
                   const std::string &pb_message) {
  const esp_err_t mark = esp_ota_mark_app_valid_cancel_rollback();
  if (mark != ESP_OK) {
    ESP_LOGE(TAG, "esp_ota_mark_app_valid_cancel_rollback failed: %s", esp_err_to_name(mark));
    pb_log("error", "firmware update to " + version + " failed");
    pb_clear_pending_ota();
    return;
  }
  ESP_LOGI(TAG, "firmware update to %s %s", version.c_str(), log_message);
  pb_log(pb_level, pb_message);
  pb_clear_pending_ota();
}

}  // namespace

void ota_boot_check(bool healthy, const char *running_version) {
  const bool has_pending = pb_has_pending_ota();
  const std::string offered = has_pending ? pb_pending_ota() : std::string();
  if (has_pending && offered != running_version) {
    pb_log("warn", "firmware update to " + offered + " failed");
    ESP_LOGW(TAG, "firmware update to %s failed; running %s", offered.c_str(), running_version);
    pb_clear_pending_ota();
    return;
  }

  const esp_partition_t *running = esp_ota_get_running_partition();
  esp_ota_img_states_t state = ESP_OTA_IMG_UNDEFINED;
  const esp_err_t err = running != nullptr ? esp_ota_get_state_partition(running, &state) : ESP_FAIL;
  if (err != ESP_OK || state == ESP_OTA_IMG_INVALID || state == ESP_OTA_IMG_ABORTED) {
    if (has_pending) {
      pb_log("warn", "firmware update to " + offered + " failed");
      ESP_LOGW(TAG, "firmware update to %s failed: invalid partition state", offered.c_str());
      pb_clear_pending_ota();
    }
    return;
  }

  if (state == ESP_OTA_IMG_VALID) {
    if (has_pending) {
      pb_log("info", "firmware update to " + offered + " ok");
      ESP_LOGI(TAG, "firmware update to %s already marked valid", offered.c_str());
      pb_clear_pending_ota();
    }
    return;
  }
  if (!has_pending && state != ESP_OTA_IMG_PENDING_VERIFY) {
    return;
  }

  // A new image is always checked here, even when an older firmware flashed it
  // without the NVS pending marker: its partition state is PENDING_VERIFY and
  // the bootloader would otherwise roll it back. A healthy image still waits
  // for the first successful sync before it is confirmed (ADR 0248).
  const std::string version = has_pending ? offered : std::string(running_version);
  if (!healthy) {
    // Do not self-confirm: reset without marking valid so the bootloader rolls
    // back to the previous image.
    ESP_LOGE(TAG, "health check failed for firmware %s; restarting for rollback", version.c_str());
    display_sleep();
    vTaskDelay(pdMS_TO_TICKS(100));
    esp_restart();
  }

  g_confirm_version = version;
  pb_ota_confirm_begin(&g_confirm);
  ESP_LOGI(TAG, "firmware update to %s booted; waiting for sync", version.c_str());
}

void ota_sync_ok() {
  if (!pb_ota_confirm_sync(&g_confirm)) {
    return;
  }
  confirm_image(g_confirm_version, "ok", "info", "firmware update to " + g_confirm_version + " ok");
}

bool ota_note_unconfirmed_start() {
  if (!pb_ota_confirm_pending(&g_confirm)) {
    return true;
  }
  const uint32_t starts = g_confirm.unconfirmed + 1;
  if (!pb_ota_confirm_unconfirmed(&g_confirm)) {
    return false;
  }
  ESP_LOGW(TAG, "no sync after %u unconfirmed starts; confirming firmware %s to avoid rollback",
           static_cast<unsigned>(starts), g_confirm_version.c_str());
  confirm_image(g_confirm_version, "confirmed without sync", "warn",
                "firmware update to " + g_confirm_version + " confirmed without sync");
  return true;
}

bool ota_install(const std::string &base_url, const std::string &version, const std::string &path,
                 const std::string &md5_hex, const PbOtaManifest &manifest) {
  ESP_LOGI(TAG, "firmware update %s -> %s", PAPERBOY_FW_VERSION, version.c_str());

  // Refuse an own-family offer without a valid signed manifest before any
  // download or flash. The signature covers the hardware, family, version and
  // SHA-256 of the image.
  std::string why;
  if (!pb_ota_manifest_verify(manifest, PAPERBOY_HARDWARE, PB_FIRMWARE_FAMILY, version, why)) {
    return fail_update(version, why);
  }

  // The panel stays quiet through download and flash; say why. The update
  // screen is not a page, so clear the shown hash to repaint after a reboot or
  // rollback.
  pb_clear_shown();
  display_show_update(version);

  const esp_partition_t *update = esp_ota_get_next_update_partition(nullptr);
  if (update == nullptr) {
    return fail_update(version, "no OTA partition");
  }
  esp_ota_handle_t handle = 0;
  esp_err_t err = esp_ota_begin(update, OTA_WITH_SEQUENTIAL_WRITES, &handle);
  if (err != ESP_OK) {
    return fail_update(version, std::string("esp_ota_begin: ") + esp_err_to_name(err));
  }

  mbedtls_md5_context md5;
  mbedtls_md5_init(&md5);
  mbedtls_sha256_context sha;
  mbedtls_sha256_init(&sha);
  if (mbedtls_md5_starts(&md5) != 0 || mbedtls_sha256_starts(&sha, 0) != 0) {
    esp_ota_abort(handle);
    mbedtls_md5_free(&md5);
    mbedtls_sha256_free(&sha);
    return fail_update(version, "digest init failed");
  }

  const std::string url = base_url + path;
  esp_http_client_config_t cfg;
  std::memset(&cfg, 0, sizeof(cfg));
  cfg.url = url.c_str();
  cfg.method = HTTP_METHOD_GET;
  cfg.timeout_ms = 30000;
  cfg.crt_bundle_attach = esp_crt_bundle_attach;
  cfg.buffer_size = 2048;
  esp_http_client_handle_t client = esp_http_client_init(&cfg);
  if (client == nullptr) {
    esp_ota_abort(handle);
    mbedtls_md5_free(&md5);
    mbedtls_sha256_free(&sha);
    return fail_update(version, "http client init failed");
  }

  if (esp_http_client_open(client, 0) != ESP_OK) {
    esp_http_client_cleanup(client);
    esp_ota_abort(handle);
    mbedtls_md5_free(&md5);
    mbedtls_sha256_free(&sha);
    return fail_update(version, "download failed");
  }
  esp_http_client_fetch_headers(client);
  const int status = esp_http_client_get_status_code(client);
  if (status != 200) {
    // Check the status before the first esp_ota_write, so an error body never
    // reaches the OTA partition.
    esp_http_client_close(client);
    esp_http_client_cleanup(client);
    esp_ota_abort(handle);
    mbedtls_md5_free(&md5);
    mbedtls_sha256_free(&sha);
    return fail_update(version, "HTTP " + std::to_string(status));
  }

  bool failed = false;
  size_t total = 0;
  for (;;) {
    const int n = esp_http_client_read(client, reinterpret_cast<char *>(g_ota_download_chunk),
                                       sizeof(g_ota_download_chunk));
    if (n < 0) {
      failed = true;
      break;
    }
    if (n == 0) {
      break;
    }
    if (mbedtls_md5_update(&md5, g_ota_download_chunk, static_cast<size_t>(n)) != 0 ||
        mbedtls_sha256_update(&sha, g_ota_download_chunk, static_cast<size_t>(n)) != 0) {
      failed = true;
      break;
    }
    const esp_err_t write_err = esp_ota_write(handle, g_ota_download_chunk, static_cast<size_t>(n));
    if (write_err != ESP_OK) {
      ESP_LOGE(TAG, "esp_ota_write failed: %s", esp_err_to_name(write_err));
      failed = true;
      break;
    }
    total += static_cast<size_t>(n);
  }
  const bool complete = esp_http_client_is_complete_data_received(client) != 0;
  esp_http_client_close(client);
  esp_http_client_cleanup(client);
  unsigned char digest[16] = {};
  unsigned char sha_digest[32] = {};
  const bool md5_finished = !failed && complete && mbedtls_md5_finish(&md5, digest) == 0;
  const bool sha_finished = !failed && complete && mbedtls_sha256_finish(&sha, sha_digest) == 0;
  mbedtls_md5_free(&md5);
  mbedtls_sha256_free(&sha);

  if (failed || !complete) {
    esp_ota_abort(handle);
    return fail_update(version, "download failed");
  }
  if (!md5_finished) {
    esp_ota_abort(handle);
    return fail_update(version, "MD5 missing");
  }
  if (!sha_finished) {
    esp_ota_abort(handle);
    return fail_update(version, "SHA-256 missing");
  }
  if (total == 0) {
    esp_ota_abort(handle);
    return fail_update(version, "empty image");
  }
  const std::string computed_sha = lower_hex(sha_digest, sizeof(sha_digest));
  if (computed_sha != manifest.sha256) {
    ESP_LOGW(TAG, "SHA-256 %s != manifest %s", computed_sha.c_str(), manifest.sha256.c_str());
    esp_ota_abort(handle);
    return fail_update(version, "SHA-256 mismatch");
  }
  const std::string computed = lower_hex(digest, sizeof(digest));
  if (computed != normalize_md5(md5_hex)) {
    ESP_LOGW(TAG, "MD5 %s != offered %s", computed.c_str(), normalize_md5(md5_hex).c_str());
    esp_ota_abort(handle);
    return fail_update(version, "MD5 mismatch");
  }

  // esp_ota_end validates the ESP-IDF app image (magic and appended SHA-256).
  err = esp_ota_end(handle);
  if (err != ESP_OK) {
    return fail_update(version, std::string("esp_ota_end: ") + esp_err_to_name(err));
  }
  err = esp_ota_set_boot_partition(update);
  if (err != ESP_OK) {
    return fail_update(version, std::string("esp_ota_set_boot_partition: ") + esp_err_to_name(err));
  }

  pb_set_pending_ota(version);
  pb_clear_shown();
  // Put the panel to sleep and cut its rails before the reset. A reset with
  // the IT8951 still powered could leave the controller in a wedged state.
  display_sleep();
  ESP_LOGI(TAG, "firmware update to %s flashed (%u bytes), restarting", version.c_str(),
           static_cast<unsigned>(total));
  fflush(stdout);
  vTaskDelay(pdMS_TO_TICKS(100));
  esp_restart();
  return true;
}
