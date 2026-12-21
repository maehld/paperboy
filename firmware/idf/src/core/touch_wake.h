// Wake-on-touch setting and the RTC memory capture shared by the GT911 wake
// stub and the boot path (issue #769).
#pragma once

#include <cstdint>

bool touch_wake_enabled();
bool touch_wake_set_enabled(bool enabled);

// Arm the RTC wake stub for one deep sleep. address is the 7-bit GT911 I2C
// address used before sleep.
void touch_wake_arm(uint8_t address);
void touch_wake_disarm();

// Consumes a captured point from the wake stub. Returns false when the wake
// stub did not capture one.
bool touch_wake_take_raw(uint16_t &raw_x, uint16_t &raw_y);
