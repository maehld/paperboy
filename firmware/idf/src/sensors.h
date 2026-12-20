// BQ27220 fuel gauge, BQ25616 charger state and SHT40 room sensor.
#pragma once

#include "proto.h"

void sensors_init();
PbBattery sensors_read_battery();
bool sensors_read_sht40(float &temperature_c, float &humidity_percent);
