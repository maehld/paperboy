// Common board interface. The build selects one board with a PAPERBOY_BOARD_*
// build flag; the shared core uses only this header.
#pragma once

#include <cstdint>

#if (defined(PAPERBOY_BOARD_STICKY) && PAPERBOY_BOARD_STICKY) + \
        (defined(PAPERBOY_BOARD_E1001) && PAPERBOY_BOARD_E1001) + \
        (defined(PAPERBOY_BOARD_E1003) && PAPERBOY_BOARD_E1003) + \
        (defined(PAPERBOY_BOARD_ESP32_LCD2004) && PAPERBOY_BOARD_ESP32_LCD2004) > 1
#error "Select exactly one board: -DPAPERBOY_BOARD_STICKY=1, -DPAPERBOY_BOARD_E1001=1, -DPAPERBOY_BOARD_E1003=1 or -DPAPERBOY_BOARD_ESP32_LCD2004=1"
#elif defined(PAPERBOY_BOARD_STICKY) && PAPERBOY_BOARD_STICKY
#include "boards/sticky/board_config.h"
#elif defined(PAPERBOY_BOARD_E1001) && PAPERBOY_BOARD_E1001
#include "boards/e1001/board_config.h"
#elif defined(PAPERBOY_BOARD_E1003) && PAPERBOY_BOARD_E1003
#include "boards/e1003/board_config.h"
#elif defined(PAPERBOY_BOARD_ESP32_LCD2004) && PAPERBOY_BOARD_ESP32_LCD2004
#include "boards/esp32-lcd2004/board_config.h"
#else
#error "Select a board with -DPAPERBOY_BOARD_STICKY=1, -DPAPERBOY_BOARD_E1001=1, -DPAPERBOY_BOARD_E1003=1 or -DPAPERBOY_BOARD_ESP32_LCD2004=1"
#endif
#ifndef PAPERBOY_BOARD_E1003
#define PAPERBOY_BOARD_E1003 0
#endif
#ifndef BOARD_TEXT_DISPLAY
#define BOARD_TEXT_DISPLAY 0
#endif
#if defined(PAPERBOY_BOARD_ESP32_LCD2004) && PAPERBOY_BOARD_ESP32_LCD2004 && !BOARD_TEXT_DISPLAY
#error "PAPERBOY_BOARD_ESP32_LCD2004 requires BOARD_TEXT_DISPLAY=1"
#endif

// Board bring-up and power.
void board_init();
const char *board_wake_reason();
// True on hardware with an IMU that can wake the board on motion (Sticky).
bool board_motion_wake_supported();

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
