// Improv Wi-Fi serial protocol over UART0 (version 1).
#pragma once

#include <cstddef>
#include <cstdint>
#include <string>

void improv_init();

// Feeds one UART0 byte into the Improv frame parser. Bytes outside an Improv
// frame go to cli_out for the line CLI fallback. Returns true when the byte
// belongs to a frame (including bytes replayed to cli_out). changed reports a
// new Wi-Fi configuration from Send Wi-Fi.
bool improv_feed_byte(uint8_t byte, bool at_cli_line_start, std::string &cli_out, bool &changed);
