// Paperboy firmware offers (ADR 0043): A/B OTA with MD5 + ESP image SHA-256
// verification and bootloader rollback (CONFIG_BOOTLOADER_APP_ROLLBACK_ENABLE).
#pragma once

#include <string>

#include "ota_manifest.h"

void ota_boot_check(bool healthy, const char *running_version);
bool ota_install(const std::string &base_url, const std::string &version, const std::string &path,
                 const std::string &md5_hex, const PbOtaManifest &manifest);
