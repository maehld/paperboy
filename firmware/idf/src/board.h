// Common board interface. The build selects one board with a PAPERBOY_BOARD_*
// build flag; the shared core uses only this header.
#pragma once

#include <cstdint>

#if defined(PAPERBOY_BOARD_STICKY) && PAPERBOY_BOARD_STICKY && defined(PAPERBOY_BOARD_E1001) && PAPERBOY_BOARD_E1001
#error "Select exactly one board: -DPAPERBOY_BOARD_STICKY=1 or -DPAPERBOY_BOARD_E1001=1"
#elif defined(PAPERBOY_BOARD_E1001) && PAPERBOY_BOARD_E1001
#include "boards/e1001/board_config.h"
#elif defined(PAPERBOY_BOARD_STICKY) && PAPERBOY_BOARD_STICKY
#include "boards/sticky/board_config.h"
#else
#error "Select a board with -DPAPERBOY_BOARD_STICKY=1 or -DPAPERBOY_BOARD_E1001=1"
#endif

// Board bring-up and power.
void board_init();
const char *board_wake_reason();
int board_wake_gpio();

// Buttons: returns true when an event was queued. The wake button starts its
// hold measurement at boot; all three are polled while awake.
bool board_poll_buttons(bool queue_events);

// Buzzer (triple tone 90 ms / 70 ms at 2.7 kHz) and optional indicator LED.
void board_beep();
void board_blink();
int board_charging_state();
bool board_usb_power();

// Puts the panel pins and rails into the board's deep-sleep holds, arms EXT1
// wake on the board buttons and the timer, and enters deep sleep (does not
// return).
[[noreturn]] void board_enter_deep_sleep(uint32_t seconds);
