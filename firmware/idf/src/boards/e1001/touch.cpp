// The Seeed reTerminal E1001 has no touch controller. The shared input task
// still calls these hooks, so the E1001 board layer provides no-op stubs.
#if defined(PAPERBOY_BOARD_E1001) && PAPERBOY_BOARD_E1001
#include "touch.h"

void touch_init() {}

void touch_set_enabled(bool enabled) { (void)enabled; }

bool touch_poll() { return false; }
#endif  // PAPERBOY_BOARD_E1001
