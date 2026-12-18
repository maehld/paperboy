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

#include "display.h"
#include "proto.h"
#include "version.h"

namespace {

constexpr const char *TAG = "ota";

struct OtaContext {
  esp_ota_handle_t handle = 0;
  bool handle_valid = false;
  bool failed = false;
  bool md5_ok = false;
  bool md5_finished = false;
  mbedtls_md5_context md5;
  unsigned char digest[16] = {};
  size_t total = 0;
};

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

esp_err_t ota_http_event(esp_http_client_event_t *evt) {
  auto *ctx = static_cast<OtaContext *>(evt->user_data);
  if (ctx == nullptr) {
    return ESP_OK;
  }
  if (evt->event_id == HTTP_EVENT_ON_DATA && evt->data != nullptr && evt->data_len > 0) {
    if (ctx->failed || !ctx->handle_valid) {
      return ESP_FAIL;
    }
    if (mbedtls_md5_update(&ctx->md5, static_cast<const unsigned char *>(evt->data),
                           static_cast<size_t>(evt->data_len)) != 0) {
      ctx->failed = true;
      return ESP_FAIL;
    }
    const esp_err_t err =
        esp_ota_write(ctx->handle, evt->data, static_cast<size_t>(evt->data_len));
    if (err != ESP_OK) {
      ESP_LOGE(TAG, "esp_ota_write failed: %s", esp_err_to_name(err));
      ctx->failed = true;
      return ESP_FAIL;
    }
    ctx->total += static_cast<size_t>(evt->data_len);
  } else if (evt->event_id == HTTP_EVENT_ON_FINISH) {
    if (!ctx->failed && ctx->md5_ok && !ctx->md5_finished) {
      if (mbedtls_md5_finish(&ctx->md5, ctx->digest) == 0) {
        ctx->md5_finished = true;
      } else {
        ctx->failed = true;
      }
    }
  }
  return ESP_OK;
}

bool fail_update(const std::string &version, const std::string &why) {
  ESP_LOGE(TAG, "firmware update to %s failed: %s", version.c_str(), why.c_str());
  pb_note_for_next_wake("firmware update to " + version + " failed");
  return false;
}

}  // namespace

void ota_boot_check(bool healthy, const char *running_version) {
  if (!pb_has_pending_ota()) {
    return;
  }
  const std::string offered = pb_pending_ota();
  if (offered != running_version) {
    pb_log("warn", "firmware update to " + offered + " failed");
    ESP_LOGW(TAG, "firmware update to %s failed; running %s", offered.c_str(), running_version);
    pb_clear_pending_ota();
    return;
  }

  const esp_partition_t *running = esp_ota_get_running_partition();
  esp_ota_img_states_t state = ESP_OTA_IMG_UNDEFINED;
  const esp_err_t err = running != nullptr ? esp_ota_get_state_partition(running, &state) : ESP_FAIL;
  if (err != ESP_OK || state == ESP_OTA_IMG_INVALID || state == ESP_OTA_IMG_ABORTED) {
    pb_log("warn", "firmware update to " + offered + " failed");
    ESP_LOGW(TAG, "firmware update to %s failed: invalid partition state", offered.c_str());
    pb_clear_pending_ota();
    return;
  }

  if (state == ESP_OTA_IMG_VALID) {
    pb_log("info", "firmware update to " + offered + " ok");
    ESP_LOGI(TAG, "firmware update to %s already marked valid", offered.c_str());
    pb_clear_pending_ota();
    return;
  }

  if (!healthy) {
    // Do not self-confirm: reset without marking valid so the bootloader rolls
    // back to the previous image.
    ESP_LOGE(TAG, "health check failed for firmware %s; restarting for rollback", offered.c_str());
    vTaskDelay(pdMS_TO_TICKS(100));
    esp_restart();
  }

  const esp_err_t mark = esp_ota_mark_app_valid_cancel_rollback();
  if (mark != ESP_OK) {
    ESP_LOGW(TAG, "esp_ota_mark_app_valid_cancel_rollback failed: %s", esp_err_to_name(mark));
    return;
  }
  ESP_LOGI(TAG, "firmware update to %s ok", offered.c_str());
  pb_log("info", "firmware update to " + offered + " ok");
  pb_clear_pending_ota();
}

bool ota_install(const std::string &base_url, const std::string &version, const std::string &path,
                 const std::string &md5_hex) {
  ESP_LOGI(TAG, "firmware update %s -> %s", PAPERBOY_FW_VERSION, version.c_str());

  // The panel stays quiet through download and flash; say why. The update
  // screen is not a page, so clear the shown hash to repaint after a reboot or
  // rollback.
  pb_clear_shown();
  display_show_text("Paperboy\n\nInstalling update\nv" + version + "\n\nDo not power off");

  const esp_partition_t *update = esp_ota_get_next_update_partition(nullptr);
  if (update == nullptr) {
    return fail_update(version, "no OTA partition");
  }
  esp_ota_handle_t handle = 0;
  esp_err_t err = esp_ota_begin(update, OTA_WITH_SEQUENTIAL_WRITES, &handle);
  if (err != ESP_OK) {
    return fail_update(version, std::string("esp_ota_begin: ") + esp_err_to_name(err));
  }

  OtaContext ctx;
  ctx.handle = handle;
  ctx.handle_valid = true;
  mbedtls_md5_init(&ctx.md5);
  if (mbedtls_md5_starts(&ctx.md5) == 0) {
    ctx.md5_ok = true;
  } else {
    esp_ota_abort(handle);
    mbedtls_md5_free(&ctx.md5);
    return fail_update(version, "MD5 init failed");
  }

  const std::string url = base_url + path;
  esp_http_client_config_t cfg;
  std::memset(&cfg, 0, sizeof(cfg));
  cfg.url = url.c_str();
  cfg.method = HTTP_METHOD_GET;
  cfg.timeout_ms = 30000;
  cfg.crt_bundle_attach = esp_crt_bundle_attach;
  cfg.buffer_size = 2048;
  cfg.event_handler = ota_http_event;
  cfg.user_data = &ctx;
  esp_http_client_handle_t client = esp_http_client_init(&cfg);
  if (client == nullptr) {
    esp_ota_abort(handle);
    mbedtls_md5_free(&ctx.md5);
    return fail_update(version, "http client init failed");
  }

  const esp_err_t perform_err = esp_http_client_perform(client);
  const int status = esp_http_client_get_status_code(client);
  esp_http_client_cleanup(client);

  if (!ctx.failed && ctx.md5_ok && !ctx.md5_finished) {
    if (mbedtls_md5_finish(&ctx.md5, ctx.digest) == 0) {
      ctx.md5_finished = true;
    } else {
      ctx.failed = true;
    }
  }
  mbedtls_md5_free(&ctx.md5);

  if (perform_err != ESP_OK || ctx.failed) {
    esp_ota_abort(handle);
    return fail_update(version, "download failed");
  }
  if (status != 200) {
    esp_ota_abort(handle);
    return fail_update(version, "HTTP " + std::to_string(status));
  }
  if (!ctx.md5_finished) {
    esp_ota_abort(handle);
    return fail_update(version, "MD5 missing");
  }
  const std::string computed = lower_hex(ctx.digest, sizeof(ctx.digest));
  if (computed != normalize_md5(md5_hex)) {
    ESP_LOGW(TAG, "MD5 %s != offered %s", computed.c_str(), normalize_md5(md5_hex).c_str());
    esp_ota_abort(handle);
    return fail_update(version, "MD5 mismatch");
  }
  if (ctx.total == 0) {
    esp_ota_abort(handle);
    return fail_update(version, "empty image");
  }

  // esp_ota_end validates the ESP-IDF app image (magic and appended SHA-256).
  err = esp_ota_end(handle);
  ctx.handle_valid = false;
  if (err != ESP_OK) {
    return fail_update(version, std::string("esp_ota_end: ") + esp_err_to_name(err));
  }
  err = esp_ota_set_boot_partition(update);
  if (err != ESP_OK) {
    return fail_update(version, std::string("esp_ota_set_boot_partition: ") + esp_err_to_name(err));
  }

  pb_set_pending_ota(version);
  pb_clear_shown();
  ESP_LOGI(TAG, "firmware update to %s flashed (%u bytes), restarting", version.c_str(),
           static_cast<unsigned>(ctx.total));
  fflush(stdout);
  vTaskDelay(pdMS_TO_TICKS(100));
  esp_restart();
  return true;
}
