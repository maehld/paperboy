// Seeed E10xx single-cell LiPo discharge curve shared by the ADC battery boards.
#pragma once

// Maps a battery voltage to a percentage with the E10xx curve, clamped 0..100.
float battery_percent_e10xx(float volts);
