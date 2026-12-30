// Text panel interface of the esp32-lcd2004 board: the HD44780 behind a
// PCF8574 I2C expander takes rows of already mapped controller bytes.
#pragma once

#include <cstdint>

bool text_panel_init();
// Re-reads the saved I2C settings, drops the current bus and initialises the
// panel again. Returns true when the panel answers on the new bus.
bool text_panel_reload();
bool text_panel_ready();
void text_panel_draw_row(int row, const uint8_t *columns, int count);
void text_panel_draw_rows(const uint8_t *rows, int row_count, int columns);
void text_panel_set_backlight(bool on);
