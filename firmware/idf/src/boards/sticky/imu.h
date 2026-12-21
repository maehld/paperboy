// LSM6DS3TR-C accelerometer wake-up interrupt on INT1 (GPIO7).
#pragma once

#include <driver/i2c_master.h>

void imu_init(i2c_master_bus_handle_t bus);
bool imu_present();

// Stops the accelerometer and gyroscope and clears the latched interrupt.
void imu_power_down();

// Configures accelerometer-only low-power wake-up on INT1 (active low,
// latched) and returns true when INT is idle high and can join EXT1.
bool imu_prepare_wake();
