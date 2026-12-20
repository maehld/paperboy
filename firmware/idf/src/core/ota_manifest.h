// Signed OTA manifest parsing and Ed25519 verification (ADR 0234).
#pragma once

#include <string>

// The fields of the signed manifest carried in the sync firmware offer.
struct PbOtaManifest {
  bool present = false;
  int schema = 0;
  std::string hardware;
  std::string family;
  std::string version;
  std::string sha256;
  std::string key_id;
  std::string signature;
};

// Canonical signed bytes: header through key_id, each line terminated by LF.
std::string pb_ota_manifest_canonical(const PbOtaManifest &m);

// Validates field formats, hardware/family/version match, a pinned key id and
// the Ed25519 signature. On failure sets why to a short reason.
bool pb_ota_manifest_verify(const PbOtaManifest &m, const std::string &expected_hardware,
                            const std::string &expected_family, const std::string &expected_version,
                            std::string &why);
