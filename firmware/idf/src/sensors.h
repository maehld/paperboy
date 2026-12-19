// Board sensors: BQ27220 fuel gauge + BQ25616 charger state on Sticky; ADC
// battery voltage with the E10xx curve on E1001; SHT4x room sensor on both.
#pragma once

#include "proto.h"

void sensors_init();
PbBattery sensors_read_battery();
bool sensors_read_sht40(float &temperature_c, float &humidity_percent);
