// Host check for the firmware Ed25519 verification (ADR 0234).
// Build and run from the repository root:
//   cc -x c -std=c11 -Ifirmware/idf/src/core firmware/idf/src/core/ed25519.cpp firmware/idf/test/test_ed25519.c -o /tmp/test_ed25519 && /tmp/test_ed25519
#include "ed25519.h"

#include <stdint.h>
#include <stdio.h>

static size_t hex(const char *s, uint8_t *out) {
  size_t n = 0;
  while (s[0] && s[1]) {
    unsigned v = 0;
    if (sscanf(s, "%2x", &v) != 1) {
      return 0;
    }
    out[n++] = (uint8_t)v;
    s += 2;
  }
  return n;
}

static int check(const char *name, const char *pk, const char *msg, const char *sig) {
  uint8_t p[32], m[1024], s[64];
  hex(pk, p);
  const size_t ml = hex(msg, m);
  hex(sig, s);
  const int ok = pb_ed25519_verify(p, m, ml, s);
  printf("%s: %s\n", name, ok ? "ok" : "FAIL");
  return ok;
}

int main(void) {
  int ok = 1;
  // RFC 8032 section 7.1, test 1 (empty message).
  ok &= check("rfc8032-1", "d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a", "",
              "e5564300c360ac729086e2cc806e828a84877f1eb8e5d974d873e065224901555fb8821590a33bacc61e39701cf9b46bd25bf5f0595bbe24655141438e7a100b");
  // RFC 8032 section 7.1, test 2 (one byte 0x72).
  ok &= check("rfc8032-2", "3d4017c3e843895a92b70aa74d1b7ebc9c982ccf2ec4968cc0cd55f12af4660c", "72",
              "92a009a9f0d4cab8720e820b5f642540a2b27b5416503f8fb3762223ebdb69da085ac1e43e15996e458f3613d0f11d8c387b2eaeb4302aeeb00d291612bb0c00");
  // A tampered message must fail.
  uint8_t p[32], s[64];
  hex("d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a", p);
  hex("e5564300c360ac729086e2cc806e828a84877f1eb8e5d974d873e065224901555fb8821590a33bacc61e39701cf9b46bd25bf5f0595bbe24655141438e7a100b", s);
  const uint8_t bad[1] = {1};
  const int rejected = !pb_ed25519_verify(p, bad, sizeof(bad), s);
  printf("tampered message rejected: %s\n", rejected ? "ok" : "FAIL");
  ok &= rejected;
  return ok ? 0 : 1;
}
