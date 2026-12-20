// Pinned Ed25519 public keys for OTA manifest verification (ADR 0234).
// Only public keys live here. The private signing key stays in release
// automation, never in the repository or on the Paperboy server.
//
// Rotation: add the next key from `ota-sign public-key -cpp` and ship a
// firmware that trusts both keys before release automation starts signing
// with the new key. Revocation: remove the compromised key entry and ship a
// firmware signed by a remaining key.
#pragma once

#include <cstddef>
#include <cstdint>

struct PbOtaKey {
  const char *key_id;
  uint8_t public_key[32];
};

static constexpr PbOtaKey PB_OTA_KEYS[] = {
    {"bdd7adf57c8b93ab",
     {0xee, 0x44, 0x82, 0xfa, 0x9e, 0xcb, 0xbb, 0x5d, 0xb6, 0xb0, 0x72, 0xe2, 0x0b, 0xa0, 0x0c, 0x50,
      0x7b, 0x6b, 0x2e, 0xa1, 0xeb, 0x38, 0xd4, 0x95, 0x33, 0x16, 0x03, 0x95, 0x78, 0xa6, 0xdf, 0xbb}},
};

static constexpr size_t PB_OTA_KEY_COUNT = sizeof(PB_OTA_KEYS) / sizeof(PB_OTA_KEYS[0]);
