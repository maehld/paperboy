#pragma once

// The Paperboy firmware version reported to register and sync. Override it
// with -DPAPERBOY_FW_VERSION="x.y.z" in platformio.ini.
#ifndef PAPERBOY_FW_VERSION
#define PAPERBOY_FW_VERSION "0.3.0"
#endif

#ifndef PAPERBOY_SELFTEST
#define PAPERBOY_SELFTEST 0
#endif
