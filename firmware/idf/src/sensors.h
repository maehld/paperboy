// Board sensors, charger state and the sensor I2C bus.
#pragma once

#include <driver/i2c_master.h>

#include "proto.h"

void sensors_init();
PbBattery sensors_read_battery();
bool sensors_read_sht40(float &temperature_c, float &humidity_percent);

// Charger state and USB/mains detection: 1 charging, 0 not charging, -1
// unknown for charging; mains is true when a cable supplies power. Returns
// false when the board cannot read its charger.
bool sensors_read_charger(bool &mains, int &charging);

// The sensor I2C bus. The E1003 shares it with the GT911 touch controller. It
// is null before sensors_init().
i2c_master_bus_handle_t sensors_i2c_bus();
