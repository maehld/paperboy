// Paperboy firmware offers (ADR 0043, 0232, 0249): A/B OTA with MD5 + ESP
// image SHA-256 verification and bootloader rollback
// (CONFIG_BOOTLOADER_APP_ROLLBACK_ENABLE).
#pragma once

#include <string>

#include "ota_manifest.h"

// Checks the boot state of a new image. A healthy pending image waits for the
// first successful sync before it is confirmed.
void ota_boot_check(bool healthy, const char *running_version);
// Confirms the pending image after the first successful sync.
void ota_sync_ok();
// Counts an unconfirmed start before a sleep or reset. Returns true when the
// caller may continue. After a bounded number of starts without a sync the
// image is confirmed so a Wi-Fi outage does not roll it back.
bool ota_note_unconfirmed_start();
bool ota_install(const std::string &base_url, const std::string &version, const std::string &path,
                 const std::string &md5_hex, const PbOtaManifest &manifest);
