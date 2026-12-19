// Board battery/charger helpers, SHT4x room sensor and shared sensor I2C bus.
#pragma once

#include <driver/i2c_master.h>

#include "proto.h"

void sensors_init();
PbBattery sensors_read_battery();
bool sensors_read_sht40(float &temperature_c, float &humidity_percent);

// Charger state and USB/mains detection. Returns false when the board cannot
// read its charger; callers then report charging unknown and power battery.
bool sensors_read_charger(bool &mains, int &charging);

// The sensor I2C bus, shared with GT911 on the E1003. May be null before
// sensors_init().
i2c_master_bus_handle_t sensors_i2c_bus();
