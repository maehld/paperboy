// Manifest field rules shared with the Go parser (ADR 0234): name tokens follow
// ident.Valid and versions follow semver.Parse.
#pragma once

#include <stdbool.h>
#include <stddef.h>

#ifdef __cplusplus
extern "C" {
#endif

bool pb_ota_valid_name(const char *s, size_t len);
bool pb_ota_valid_version(const char *s, size_t len);

#ifdef __cplusplus
}
#endif
