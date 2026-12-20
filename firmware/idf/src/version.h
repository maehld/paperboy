#pragma once

// The Paperboy firmware version reported to register and sync. The build
// injects it from VERSION through extra_env.py (ADR 0235); a build without
// that script reports "dev".
#ifndef PAPERBOY_FW_VERSION
#define PAPERBOY_FW_VERSION "dev"
#endif

#ifndef PAPERBOY_SELFTEST
#define PAPERBOY_SELFTEST 0
#endif
