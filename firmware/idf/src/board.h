// Board header and common API. Selects the Sticky or E1001 pin map at compile
// time; the shared protocol, network and OTA code use only this header.
#pragma once

#include <cstdint>

#if defined(PAPERBOY_BOARD_E1001)
#include "board_e1001.h"
#else
#include "board_sticky.h"
#endif

// Board bring-up and power.
void board_init();
const char *board_wake_reason();
int board_wake_gpio();

// Buttons: returns true when an event was queued. The wake button starts its
// hold measurement at boot; all three are polled while awake.
bool board_poll_buttons(bool queue_events);

// Buzzer (triple tone 90 ms / 70 ms at 2.7 kHz), blink LED, charger STAT and
// USB power.
void board_beep();
void board_blink();
int board_charging_state();
bool board_usb_power();

// Puts the panel pins and rails into the board's deep-sleep holds, arms EXT1
// wake on the three buttons and the timer, and enters deep sleep (does not
// return).
[[noreturn]] void board_enter_deep_sleep(uint32_t seconds);
