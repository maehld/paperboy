// The LCD2004 has no touch controller. The shared code still calls these
// hooks, so the board layer provides no-op stubs.
#if defined(PAPERBOY_BOARD_ESP32_LCD2004) && PAPERBOY_BOARD_ESP32_LCD2004
#include "touch.h"

bool touch_supported() { return false; }

void touch_init() {}

void touch_set_enabled(bool enabled) { (void) enabled; }

bool touch_poll() { return false; }

bool touch_prepare_deep_sleep() { return false; }
#endif  // PAPERBOY_BOARD_ESP32_LCD2004
