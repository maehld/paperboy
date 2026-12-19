#pragma once

// The Paperboy firmware version reported to register and sync. Override it
// with -DPAPERBOY_FW_VERSION="x.y.z" in platformio.ini.
#ifndef PAPERBOY_FW_VERSION
#define PAPERBOY_FW_VERSION "0.2.0"
#endif

#ifndef PAPERBOY_FRAME_RAW
#define PAPERBOY_FRAME_RAW 0
#endif

#ifndef PAPERBOY_SELFTEST
#define PAPERBOY_SELFTEST 0
#endif

#ifndef PAPERBOY_SPIKE_BROKEN_OTA
#define PAPERBOY_SPIKE_BROKEN_OTA 0
#endif
