// Pin map, geometry and hardware identity of the supported reTerminal boards.
// Board selection is a build define set in platformio.ini; the default is the
// Sticky so existing environments keep building without extra flags.
#pragma once

#include <cstddef>
#include <cstdint>

#ifndef PAPERBOY_BOARD_E1003
#define PAPERBOY_BOARD_E1003 0
#endif

#if PAPERBOY_BOARD_E1003
#include "board_e1003.h"
#else
#include "board_sticky.h"
#endif

// Board bring-up and power.
void board_init();
const char *board_wake_reason();
int board_wake_gpio();

// Buttons: returns true when an event was queued. The wake button starts its
// hold measurement at boot; all board buttons are polled while awake.
bool board_poll_buttons(bool queue_events);

// Buzzer and indicator LED (triple tone 90 ms / 70 ms at 2.7 kHz). board_blink
// is a no-op on boards without a user LED in this firmware.
void board_beep();
void board_blink();

// Charger state (1 charging, 0 not charging, -1 unknown) and USB/mains
// detection. The Sticky reads BQ25616 STAT and GPIO9; the E1003 asks its
// SY6974B helper on the shared I2C bus.
int board_charging_state();
bool board_usb_power();

// Puts the panel pins and rails into the board's deep-sleep holds, arms EXT1
// wake on the board buttons and the timer, and enters deep sleep (does not
// return).
[[noreturn]] void board_enter_deep_sleep(uint32_t seconds);
