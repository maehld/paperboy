// The LCD2004 board has no battery, charger or room sensor.
#if defined(PAPERBOY_BOARD_ESP32_LCD2004) && PAPERBOY_BOARD_ESP32_LCD2004
#include "sensors.h"

#include <cmath>

void sensors_init() {}

PbBattery sensors_read_battery() {
  PbBattery b;
  b.charging = -1;
  return b;
}

bool sensors_read_sht40(float &temperature_c, float &humidity_percent) {
  temperature_c = NAN;
  humidity_percent = NAN;
  return false;
}

bool sensors_read_charger(bool &mains, int &charging) {
  mains = true;
  charging = -1;
  return false;
}

i2c_master_bus_handle_t sensors_i2c_bus() { return nullptr; }
#endif  // PAPERBOY_BOARD_ESP32_LCD2004
