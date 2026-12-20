// Signed OTA manifest verification for the own ESP-IDF firmware family
// (ADR 0234). The canonical byte sequence matches the Go signer and server.
#include "ota_manifest.h"

#include <cstdint>
#include <cstring>

#include "ed25519.h"
#include "ota_keys.h"

namespace {

constexpr const char *MANIFEST_HEADER = "paperboy-ota-v1";

bool is_lower_hex(const std::string &s, size_t expected) {
  if (s.size() != expected) {
    return false;
  }
  for (char c : s) {
    if (!((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f'))) {
      return false;
    }
  }
  return true;
}

int hex_nibble(char c) {
  if (c >= '0' && c <= '9') {
    return c - '0';
  }
  if (c >= 'a' && c <= 'f') {
    return c - 'a' + 10;
  }
  return -1;
}

bool decode_hex(const std::string &s, uint8_t *out, size_t len) {
  if (s.size() != len * 2) {
    return false;
  }
  for (size_t i = 0; i < len; i++) {
    const int hi = hex_nibble(s[2 * i]);
    const int lo = hex_nibble(s[2 * i + 1]);
    if (hi < 0 || lo < 0) {
      return false;
    }
    out[i] = static_cast<uint8_t>((hi << 4) | lo);
  }
  return true;
}

bool valid_token(const std::string &s) {
  if (s.empty() || s.size() > 64) {
    return false;
  }
  for (char c : s) {
    const bool ok = (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
                    c == '.' || c == '_' || c == '+' || c == '-';
    if (!ok) {
      return false;
    }
  }
  return true;
}

const PbOtaKey *find_key(const std::string &key_id) {
  for (size_t i = 0; i < PB_OTA_KEY_COUNT; i++) {
    if (key_id == PB_OTA_KEYS[i].key_id) {
      return &PB_OTA_KEYS[i];
    }
  }
  return nullptr;
}

}  // namespace

std::string pb_ota_manifest_canonical(const PbOtaManifest &m) {
  std::string out;
  out += MANIFEST_HEADER;
  out += "\nschema: ";
  out += std::to_string(m.schema);
  out += "\nhardware: ";
  out += m.hardware;
  out += "\nfamily: ";
  out += m.family;
  out += "\nversion: ";
  out += m.version;
  out += "\nsha256: ";
  out += m.sha256;
  out += "\nkey_id: ";
  out += m.key_id;
  out += "\n";
  return out;
}

bool pb_ota_manifest_verify(const PbOtaManifest &m, const std::string &expected_hardware,
                            const std::string &expected_family, const std::string &expected_version,
                            std::string &why) {
  if (!m.present) {
    why = "manifest missing";
    return false;
  }
  if (m.schema != 1) {
    why = "unsupported manifest schema";
    return false;
  }
  if (!valid_token(m.hardware) || !valid_token(m.family) || !valid_token(m.version)) {
    why = "invalid manifest fields";
    return false;
  }
  if (!is_lower_hex(m.sha256, 64)) {
    why = "invalid manifest sha256";
    return false;
  }
  if (!is_lower_hex(m.key_id, 16)) {
    why = "invalid manifest key id";
    return false;
  }
  if (!is_lower_hex(m.signature, 128)) {
    why = "invalid manifest signature format";
    return false;
  }
  if (m.hardware != expected_hardware) {
    why = "manifest hardware mismatch";
    return false;
  }
  if (m.family != expected_family) {
    why = "manifest family mismatch";
    return false;
  }
  if (m.version != expected_version) {
    why = "manifest version mismatch";
    return false;
  }
  const PbOtaKey *key = find_key(m.key_id);
  if (key == nullptr) {
    why = "unknown or revoked key id";
    return false;
  }
  uint8_t signature[64];
  if (!decode_hex(m.signature, signature, sizeof(signature))) {
    why = "invalid manifest signature format";
    return false;
  }
  const std::string canonical = pb_ota_manifest_canonical(m);
  if (!pb_ed25519_verify(key->public_key, reinterpret_cast<const uint8_t *>(canonical.data()),
                         canonical.size(), signature)) {
    why = "manifest signature invalid";
    return false;
  }
  return true;
}
