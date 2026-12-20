// RFC 8032 Ed25519 verification and SHA-512 (ADR 0234).
// Field elements use 16 limbs of 16 bits with int64_t intermediates. This is
// portable to the 32-bit ESP32-S3 and has no external dependencies. The file
// stays C-compatible so a host compiler can test it with the same code.
#include "ed25519.h"

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>
#include <string.h>

// ---------------------------------------------------------------------------
// SHA-512 (FIPS 180-4)

static const uint64_t SHA512_K[80] = {
    0x428a2f98d728ae22ULL, 0x7137449123ef65cdULL, 0xb5c0fbcfec4d3b2fULL, 0xe9b5dba58189dbbcULL,
    0x3956c25bf348b538ULL, 0x59f111f1b605d019ULL, 0x923f82a4af194f9bULL, 0xab1c5ed5da6d8118ULL,
    0xd807aa98a3030242ULL, 0x12835b0145706fbeULL, 0x243185be4ee4b28cULL, 0x550c7dc3d5ffb4e2ULL,
    0x72be5d74f27b896fULL, 0x80deb1fe3b1696b1ULL, 0x9bdc06a725c71235ULL, 0xc19bf174cf692694ULL,
    0xe49b69c19ef14ad2ULL, 0xefbe4786384f25e3ULL, 0x0fc19dc68b8cd5b5ULL, 0x240ca1cc77ac9c65ULL,
    0x2de92c6f592b0275ULL, 0x4a7484aa6ea6e483ULL, 0x5cb0a9dcbd41fbd4ULL, 0x76f988da831153b5ULL,
    0x983e5152ee66dfabULL, 0xa831c66d2db43210ULL, 0xb00327c898fb213fULL, 0xbf597fc7beef0ee4ULL,
    0xc6e00bf33da88fc2ULL, 0xd5a79147930aa725ULL, 0x06ca6351e003826fULL, 0x142929670a0e6e70ULL,
    0x27b70a8546d22ffcULL, 0x2e1b21385c26c926ULL, 0x4d2c6dfc5ac42aedULL, 0x53380d139d95b3dfULL,
    0x650a73548baf63deULL, 0x766a0abb3c77b2a8ULL, 0x81c2c92e47edaee6ULL, 0x92722c851482353bULL,
    0xa2bfe8a14cf10364ULL, 0xa81a664bbc423001ULL, 0xc24b8b70d0f89791ULL, 0xc76c51a30654be30ULL,
    0xd192e819d6ef5218ULL, 0xd69906245565a910ULL, 0xf40e35855771202aULL, 0x106aa07032bbd1b8ULL,
    0x19a4c116b8d2d0c8ULL, 0x1e376c085141ab53ULL, 0x2748774cdf8eeb99ULL, 0x34b0bcb5e19b48a8ULL,
    0x391c0cb3c5c95a63ULL, 0x4ed8aa4ae3418acbULL, 0x5b9cca4f7763e373ULL, 0x682e6ff3d6b2b8a3ULL,
    0x748f82ee5defb2fcULL, 0x78a5636f43172f60ULL, 0x84c87814a1f0ab72ULL, 0x8cc702081a6439ecULL,
    0x90befffa23631e28ULL, 0xa4506cebde82bde9ULL, 0xbef9a3f7b2c67915ULL, 0xc67178f2e372532bULL,
    0xca273eceea26619cULL, 0xd186b8c721c0c207ULL, 0xeada7dd6cde0eb1eULL, 0xf57d4f7fee6ed178ULL,
    0x06f067aa72176fbaULL, 0x0a637dc5a2c898a6ULL, 0x113f9804bef90daeULL, 0x1b710b35131c471bULL,
    0x28db77f523047d84ULL, 0x32caab7b40c72493ULL, 0x3c9ebe0a15c9bebcULL, 0x431d67c49c100d4cULL,
    0x4cc5d4becb3e42b6ULL, 0x597f299cfc657e2aULL, 0x5fcb6fab3ad6faecULL, 0x6c44198c4a475817ULL,
};

static uint64_t rotr64(uint64_t x, int n) { return (x >> n) | (x << (64 - n)); }

static void sha512_block(uint64_t state[8], const uint8_t block[128]) {
  uint64_t w[80];
  for (int i = 0; i < 16; i++) {
    uint64_t v = 0;
    for (int j = 0; j < 8; j++) {
      v = (v << 8) | block[i * 8 + j];
    }
    w[i] = v;
  }
  for (int i = 16; i < 80; i++) {
    const uint64_t s0 = rotr64(w[i - 15], 1) ^ rotr64(w[i - 15], 8) ^ (w[i - 15] >> 7);
    const uint64_t s1 = rotr64(w[i - 2], 19) ^ rotr64(w[i - 2], 61) ^ (w[i - 2] >> 6);
    w[i] = w[i - 16] + s0 + w[i - 7] + s1;
  }
  uint64_t a = state[0], b = state[1], c = state[2], d = state[3];
  uint64_t e = state[4], f = state[5], g = state[6], h = state[7];
  for (int i = 0; i < 80; i++) {
    const uint64_t s1 = rotr64(e, 14) ^ rotr64(e, 18) ^ rotr64(e, 41);
    const uint64_t ch = (e & f) ^ (~e & g);
    const uint64_t t1 = h + s1 + ch + SHA512_K[i] + w[i];
    const uint64_t s0 = rotr64(a, 28) ^ rotr64(a, 34) ^ rotr64(a, 39);
    const uint64_t maj = (a & b) ^ (a & c) ^ (b & c);
    const uint64_t t2 = s0 + maj;
    h = g;
    g = f;
    f = e;
    e = d + t1;
    d = c;
    c = b;
    b = a;
    a = t1 + t2;
  }
  state[0] += a;
  state[1] += b;
  state[2] += c;
  state[3] += d;
  state[4] += e;
  state[5] += f;
  state[6] += g;
  state[7] += h;
}

typedef struct {
  uint64_t state[8];
  uint8_t buf[128];
  size_t buf_len;
  uint64_t total_len;
} Sha512;

static void sha512_init(Sha512 *ctx) {
  ctx->state[0] = 0x6a09e667f3bcc908ULL;
  ctx->state[1] = 0xbb67ae8584caa73bULL;
  ctx->state[2] = 0x3c6ef372fe94f82bULL;
  ctx->state[3] = 0xa54ff53a5f1d36f1ULL;
  ctx->state[4] = 0x510e527fade682d1ULL;
  ctx->state[5] = 0x9b05688c2b3e6c1fULL;
  ctx->state[6] = 0x1f83d9abfb41bd6bULL;
  ctx->state[7] = 0x5be0cd19137e2179ULL;
  ctx->buf_len = 0;
  ctx->total_len = 0;
}

static void sha512_update(Sha512 *ctx, const uint8_t *data, size_t len) {
  ctx->total_len += (uint64_t)len;
  while (len > 0) {
    const size_t space = sizeof(ctx->buf) - ctx->buf_len;
    const size_t take = len < space ? len : space;
    memcpy(ctx->buf + ctx->buf_len, data, take);
    ctx->buf_len += take;
    data += take;
    len -= take;
    if (ctx->buf_len == sizeof(ctx->buf)) {
      sha512_block(ctx->state, ctx->buf);
      ctx->buf_len = 0;
    }
  }
}

static void sha512_finish(Sha512 *ctx, uint8_t out[64]) {
  const uint64_t bit_len = ctx->total_len * 8ULL;
  uint8_t pad[128] = {0};
  pad[0] = 0x80;
  const size_t pad_len = (ctx->buf_len < 112) ? (112 - ctx->buf_len) : (240 - ctx->buf_len);
  const uint8_t *p = pad;
  size_t left = pad_len;
  while (left > 0) {
    const size_t space = sizeof(ctx->buf) - ctx->buf_len;
    const size_t take = left < space ? left : space;
    memcpy(ctx->buf + ctx->buf_len, p, take);
    ctx->buf_len += take;
    p += take;
    left -= take;
    if (ctx->buf_len == sizeof(ctx->buf)) {
      sha512_block(ctx->state, ctx->buf);
      ctx->buf_len = 0;
    }
  }
  uint8_t len_bytes[16] = {0};
  for (int i = 0; i < 8; i++) {
    len_bytes[15 - i] = (uint8_t)(bit_len >> (8 * i));
  }
  memcpy(ctx->buf + ctx->buf_len, len_bytes, sizeof(len_bytes));
  ctx->buf_len += sizeof(len_bytes);
  if (ctx->buf_len == sizeof(ctx->buf)) {
    sha512_block(ctx->state, ctx->buf);
  }
  for (int i = 0; i < 8; i++) {
    for (int j = 0; j < 8; j++) {
      out[i * 8 + j] = (uint8_t)(ctx->state[i] >> (56 - 8 * j));
    }
  }
}

// ---------------------------------------------------------------------------
// Field arithmetic modulo p = 2^255 - 19.

typedef int64_t Fe[16];

static int64_t floor_div_65536(int64_t x) {
  if (x >= 0) {
    return x >> 16;
  }
  return -(((-x) + 65535) >> 16);
}

static void fe_zero(Fe a) { memset(a, 0, sizeof(Fe)); }

static void fe_one(Fe a) {
  fe_zero(a);
  a[0] = 1;
}

static void fe_copy(Fe out, const Fe in) { memcpy(out, in, sizeof(Fe)); }

// Brings every limb into [0, 65535], folding carries above limb 15 with
// 2^256 == 38 (mod p).
static void fe_carry(Fe a) {
  for (int pass = 0; pass < 3; pass++) {
    for (int i = 0; i < 16; i++) {
      const int64_t c = floor_div_65536(a[i]);
      a[i] -= c * 65536;
      if (i < 15) {
        a[i + 1] += c;
      } else {
        a[0] += c * 38;
      }
    }
  }
}

static void fe_add(Fe out, const Fe a, const Fe b) {
  for (int i = 0; i < 16; i++) {
    out[i] = a[i] + b[i];
  }
  fe_carry(out);
}

static void fe_sub(Fe out, const Fe a, const Fe b) {
  for (int i = 0; i < 16; i++) {
    out[i] = a[i] - b[i];
  }
  fe_carry(out);
}

static void fe_mul(Fe out, const Fe a, const Fe b) {
  int64_t t[31] = {0};
  for (int i = 0; i < 16; i++) {
    for (int j = 0; j < 16; j++) {
      t[i + j] += a[i] * b[j];
    }
  }
  for (int i = 16; i < 31; i++) {
    t[i - 16] += 38 * t[i];
  }
  for (int i = 0; i < 16; i++) {
    out[i] = t[i];
  }
  fe_carry(out);
}

static void fe_sq(Fe out, const Fe a) { fe_mul(out, a, a); }

static void fe_frombytes(Fe out, const uint8_t s[32]) {
  for (int i = 0; i < 16; i++) {
    out[i] = (int64_t)s[2 * i] | ((int64_t)s[2 * i + 1] << 8);
  }
  out[15] &= 0x7fff;
}

static bool fe_bytes_ge_p(const uint8_t s[32]) {
  for (int i = 31; i >= 0; i--) {
    uint8_t pbyte = 0xff;
    if (i == 0) {
      pbyte = 0xed;
    } else if (i == 31) {
      pbyte = 0x7f;
    }
    if (s[i] != pbyte) {
      return s[i] > pbyte;
    }
  }
  return true;
}

static bool fe_ge_p(const Fe a) {
  for (int i = 15; i >= 0; i--) {
    const int64_t p = (i == 0) ? 0xffed : ((i == 15) ? 0x7fff : 0xffff);
    if (a[i] != p) {
      return a[i] > p;
    }
  }
  return true;
}

static void fe_sub_p(Fe a) {
  int64_t borrow = 0;
  for (int i = 0; i < 16; i++) {
    const int64_t p = (i == 0) ? 0xffed : ((i == 15) ? 0x7fff : 0xffff);
    int64_t v = a[i] - p - borrow;
    if (v < 0) {
      v += 65536;
      borrow = 1;
    } else {
      borrow = 0;
    }
    a[i] = v;
  }
}

static void fe_canonical(Fe a) {
  fe_carry(a);
  while (fe_ge_p(a)) {
    fe_sub_p(a);
  }
}

static void fe_tobytes(uint8_t out[32], const Fe in) {
  Fe a;
  fe_copy(a, in);
  fe_canonical(a);
  for (int i = 0; i < 16; i++) {
    out[2 * i] = (uint8_t)(a[i] & 0xff);
    out[2 * i + 1] = (uint8_t)((a[i] >> 8) & 0xff);
  }
}

static bool fe_equal(const Fe a, const Fe b) {
  Fe ca, cb;
  fe_copy(ca, a);
  fe_copy(cb, b);
  fe_canonical(ca);
  fe_canonical(cb);
  return memcmp(ca, cb, sizeof(Fe)) == 0;
}

static bool fe_iszero(const Fe a) {
  Fe c;
  fe_copy(c, a);
  fe_canonical(c);
  for (int i = 0; i < 16; i++) {
    if (c[i] != 0) {
      return false;
    }
  }
  return true;
}

static void fe_neg(Fe out, const Fe a) {
  Fe zero;
  fe_zero(zero);
  fe_sub(out, zero, a);
}

static void fe_pow(Fe out, const Fe base, const uint8_t exp[32]) {
  Fe result;
  fe_one(result);
  Fe b;
  fe_copy(b, base);
  for (int i = 0; i < 256; i++) {
    if ((exp[i >> 3] >> (i & 7)) & 1) {
      fe_mul(result, result, b);
    }
    fe_sq(b, b);
  }
  fe_copy(out, result);
}

// p - 2 and (p + 3) / 8 in little endian.
static const uint8_t FE_P_MINUS_2[32] = {
    0xeb, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
    0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x7f,
};
static const uint8_t FE_P_PLUS_3_OVER_8[32] = {
    0xfe, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
    0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x0f,
};
static const uint8_t FE_SQRT_M1[32] = {
    0xb0, 0xa0, 0x0e, 0x4a, 0x27, 0x1b, 0xee, 0xc4, 0x78, 0xe4, 0x2f, 0xad, 0x06, 0x18, 0x43, 0x2f,
    0xa7, 0xd7, 0xfb, 0x3d, 0x99, 0x00, 0x4d, 0x2b, 0x0b, 0xdf, 0xc1, 0x4f, 0x80, 0x24, 0x83, 0x2b,
};
static const uint8_t FE_D[32] = {
    0xa3, 0x78, 0x59, 0x13, 0xca, 0x4d, 0xeb, 0x75, 0xab, 0xd8, 0x41, 0x41, 0x4d, 0x0a, 0x70, 0x00,
    0x98, 0xe8, 0x79, 0x77, 0x79, 0x40, 0xc7, 0x8c, 0x73, 0xfe, 0x6f, 0x2b, 0xee, 0x6c, 0x03, 0x52,
};
static const uint8_t FE_TWO_D[32] = {
    0x59, 0xf1, 0xb2, 0x26, 0x94, 0x9b, 0xd6, 0xeb, 0x56, 0xb1, 0x83, 0x82, 0x9a, 0x14, 0xe0, 0x00,
    0x30, 0xd1, 0xf3, 0xee, 0xf2, 0x80, 0x8e, 0x19, 0xe7, 0xfc, 0xdf, 0x56, 0xdc, 0xd9, 0x06, 0x24,
};
static const uint8_t FE_BASE_POINT[32] = {
    0x58, 0x66, 0x66, 0x66, 0x66, 0x66, 0x66, 0x66, 0x66, 0x66, 0x66, 0x66, 0x66, 0x66, 0x66, 0x66,
    0x66, 0x66, 0x66, 0x66, 0x66, 0x66, 0x66, 0x66, 0x66, 0x66, 0x66, 0x66, 0x66, 0x66, 0x66, 0x66,
};

// ---------------------------------------------------------------------------
// Extended twisted Edwards points (X:Y:Z:T) with x=X/Z, y=Y/Z, xy=T/Z.

typedef struct {
  Fe X;
  Fe Y;
  Fe Z;
  Fe T;
} Ge;

static void ge_identity(Ge *p) {
  fe_zero(p->X);
  fe_one(p->Y);
  fe_one(p->Z);
  fe_zero(p->T);
}

static void ge_add(Ge *out, const Ge *p, const Ge *q) {
  Fe p_yx, p_yx2, q_yx, q_yx2;
  fe_sub(p_yx, p->Y, p->X);
  fe_add(p_yx2, p->Y, p->X);
  fe_sub(q_yx, q->Y, q->X);
  fe_add(q_yx2, q->Y, q->X);

  Fe a, b, c, d, e, f, g, h;
  fe_mul(a, p_yx, q_yx);
  fe_mul(b, p_yx2, q_yx2);

  Fe d_const;
  fe_frombytes(d_const, FE_TWO_D);
  fe_mul(c, p->T, q->T);
  fe_mul(c, c, d_const);

  Fe two;
  fe_zero(two);
  two[0] = 2;
  fe_mul(d, p->Z, q->Z);
  fe_mul(d, d, two);

  fe_sub(e, b, a);
  fe_sub(f, d, c);
  fe_add(g, d, c);
  fe_add(h, b, a);

  Ge result;
  fe_mul(result.X, e, f);
  fe_mul(result.Y, g, h);
  fe_mul(result.T, e, h);
  fe_mul(result.Z, f, g);
  *out = result;
}

static void ge_neg(Ge *out, const Ge *p) {
  Ge result;
  fe_copy(result.Y, p->Y);
  fe_copy(result.Z, p->Z);
  fe_neg(result.X, p->X);
  fe_neg(result.T, p->T);
  *out = result;
}

static bool ge_frombytes(Ge *h, const uint8_t s[32]) {
  uint8_t y_bytes[32];
  memcpy(y_bytes, s, 32);
  const int sign = (y_bytes[31] >> 7) & 1;
  y_bytes[31] &= 0x7f;
  if (fe_bytes_ge_p(y_bytes)) {
    return false;
  }

  Fe y, y2, u, v, one, d_const;
  fe_frombytes(y, s);
  fe_sq(y2, y);
  fe_one(one);
  fe_sub(u, y2, one);
  fe_frombytes(d_const, FE_D);
  fe_mul(v, y2, d_const);
  fe_add(v, v, one);

  Fe v_inv, ratio, x, x2, sqrt_m1;
  fe_pow(v_inv, v, FE_P_MINUS_2);
  fe_mul(ratio, u, v_inv);
  fe_pow(x, ratio, FE_P_PLUS_3_OVER_8);
  fe_sq(x2, x);
  if (!fe_equal(x2, ratio)) {
    fe_frombytes(sqrt_m1, FE_SQRT_M1);
    fe_mul(x, x, sqrt_m1);
    fe_sq(x2, x);
    if (!fe_equal(x2, ratio)) {
      return false;
    }
  }
  if (fe_iszero(x) && sign == 1) {
    return false;
  }
  Fe canonical_x;
  fe_copy(canonical_x, x);
  fe_canonical(canonical_x);
  if ((int)(canonical_x[0] & 1) != sign) {
    fe_neg(x, x);
  }
  fe_copy(h->X, x);
  fe_copy(h->Y, y);
  fe_one(h->Z);
  fe_mul(h->T, h->X, h->Y);
  return true;
}

// ---------------------------------------------------------------------------
// Scalars modulo L = 2^252 + 27742317777372353535851937790883648493.

static const uint32_t SC_L[8] = {
    0x5cf5d3edU, 0x5812631aU, 0xa2f79cd6U, 0x14def9deU,
    0x00000000U, 0x00000000U, 0x00000000U, 0x10000000U,
};

static bool sc_ge_l(const uint32_t a[8]) {
  for (int i = 7; i >= 0; i--) {
    if (a[i] != SC_L[i]) {
      return a[i] > SC_L[i];
    }
  }
  return true;
}

static void sc_sub_l(uint32_t a[8]) {
  uint64_t borrow = 0;
  for (int i = 0; i < 8; i++) {
    const uint64_t v = (uint64_t)a[i] - SC_L[i] - borrow;
    a[i] = (uint32_t)v;
    borrow = (v >> 63) & 1ULL;
  }
}

static void sc_reduce(const uint8_t in[64], uint8_t out[32]) {
  uint32_t r[8] = {0};
  for (int bit = 511; bit >= 0; bit--) {
    uint32_t carry = (in[bit >> 3] >> (bit & 7)) & 1U;
    for (int i = 0; i < 8; i++) {
      const uint32_t next = r[i] >> 31;
      r[i] = (r[i] << 1) | carry;
      carry = next;
    }
    if (sc_ge_l(r)) {
      sc_sub_l(r);
    }
  }
  for (int i = 0; i < 8; i++) {
    out[4 * i] = (uint8_t)(r[i] & 0xff);
    out[4 * i + 1] = (uint8_t)((r[i] >> 8) & 0xff);
    out[4 * i + 2] = (uint8_t)((r[i] >> 16) & 0xff);
    out[4 * i + 3] = (uint8_t)((r[i] >> 24) & 0xff);
  }
}

static bool sc_less_than_l(const uint8_t s[32]) {
  static const uint8_t L_BYTES[32] = {
      0xed, 0xd3, 0xf5, 0x5c, 0x1a, 0x63, 0x12, 0x58, 0xd6, 0x9c, 0xf7, 0xa2, 0xde, 0xf9, 0xde, 0x14,
      0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x10,
  };
  for (int i = 31; i >= 0; i--) {
    if (s[i] != L_BYTES[i]) {
      return s[i] < L_BYTES[i];
    }
  }
  return false;
}

static bool scalar_bit(const uint8_t s[32], int bit) { return ((s[bit >> 3] >> (bit & 7)) & 1U) != 0; }

// Computes [s]B - [k]A into out.
static void ge_double_scalarmult_base_neg(Ge *out, const uint8_t s[32], const Ge *a, const uint8_t k[32]) {
  Ge base;
  ge_frombytes(&base, FE_BASE_POINT);
  Ge neg_a;
  ge_neg(&neg_a, a);
  Ge r;
  ge_identity(&r);
  for (int bit = 255; bit >= 0; bit--) {
    Ge doubled;
    ge_add(&doubled, &r, &r);
    r = doubled;
    if (scalar_bit(s, bit)) {
      Ge next;
      ge_add(&next, &r, &base);
      r = next;
    }
    if (scalar_bit(k, bit)) {
      Ge next;
      ge_add(&next, &r, &neg_a);
      r = next;
    }
  }
  *out = r;
}

static void ge_tobytes(uint8_t out[32], const Ge *p) {
  Fe z_inv, x, y;
  fe_pow(z_inv, p->Z, FE_P_MINUS_2);
  fe_mul(x, p->X, z_inv);
  fe_mul(y, p->Y, z_inv);
  fe_tobytes(out, y);
  Fe canonical_x;
  fe_copy(canonical_x, x);
  fe_canonical(canonical_x);
  if ((canonical_x[0] & 1) != 0) {
    out[31] |= 0x80;
  }
}

bool pb_ed25519_verify(const uint8_t public_key[32], const uint8_t *message, size_t message_len,
                       const uint8_t signature[64]) {
  const uint8_t *r_bytes = signature;
  const uint8_t *s_bytes = signature + 32;
  if (!sc_less_than_l(s_bytes)) {
    return false;
  }
  Ge a;
  if (!ge_frombytes(&a, public_key)) {
    return false;
  }

  // k = SHA-512(R || A || M) mod L
  Sha512 hash;
  sha512_init(&hash);
  sha512_update(&hash, r_bytes, 32);
  sha512_update(&hash, public_key, 32);
  if (message_len > 0) {
    sha512_update(&hash, message, message_len);
  }
  uint8_t digest[64];
  sha512_finish(&hash, digest);
  uint8_t k[32];
  sc_reduce(digest, k);

  // R' = [S]B - [k]A; a valid signature has R' == R.
  Ge r_prime;
  ge_double_scalarmult_base_neg(&r_prime, s_bytes, &a, k);
  uint8_t encoded[32];
  ge_tobytes(encoded, &r_prime);
  uint8_t diff = 0;
  for (int i = 0; i < 32; i++) {
    diff |= (uint8_t)(encoded[i] ^ r_bytes[i]);
  }
  return diff == 0;
}
