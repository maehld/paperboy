// Minimal RFC 8032 Ed25519 verification for OTA manifests (ADR 0234).
// Own implementation with no external dependency; mbedTLS 3.6 does not
// implement Ed25519. Only verification is needed on the device.
#pragma once

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

// Verifies a 64-byte Ed25519 signature over message with a 32-byte public key.
// Returns false for malformed keys or signatures and for a failed check.
bool pb_ed25519_verify(const uint8_t public_key[32], const uint8_t *message, size_t message_len,
                       const uint8_t signature[64]);
