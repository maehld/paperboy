// Shared SHT4x/SHT40 room sensor read for all board sensor adapters.
#pragma once

#include <driver/i2c_master.h>

// Reads one high-repeatability temperature and humidity sample. Returns false
// on a bus error or CRC mismatch; the caller holds the sensor bus lock.
bool sht4x_read(i2c_master_dev_handle_t dev, float &temperature_c, float &humidity_percent);
