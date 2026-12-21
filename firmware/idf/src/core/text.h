// Shared text-display path for the LCD2004 firmware (ADR 0044, 0045, 0117,
// 0118, 0155): text answer parsing, scroll boxes, rows and the HD44780 mapping.
#pragma once

#include <cstdint>
#include <string>
#include <vector>

struct cJSON;

enum class PbTextDirection : uint8_t {
  Horizontal = 0,
  Vertical = 1,
  Both = 2,
};

// One scrolling text box (ADR 0118). The server names its position and size in
// characters, the full lines, the first window, the direction and the step.
struct PbTextScrollBox {
  int row = 0;
  int col = 0;
  int width = 0;
  int height = 1;
  PbTextDirection direction = PbTextDirection::Horizontal;
  std::string align = "left";
  uint32_t step_ms = 300;
  uint32_t offset = 0;   // characters for horizontal, lines for vertical
  uint32_t next_ms = 0;  // pb_millis() of the next step
  std::vector<std::string> lines;   // full content, not cut to the box
  std::vector<std::string> window;  // first visible lines, aligned by the server
};

// Text content of a sync or text poll answer.
struct PbTextContent {
  std::vector<std::string> lines;
  std::vector<PbTextScrollBox> scrolls;
  std::string hash;
  bool scroll_changed = false;
};

// Parses a sync or poll text object. Returns false when the object has no hash.
bool pb_text_parse(cJSON *text, PbTextContent &out);

// Applies the content to the text model. Returns true when the display has to
// repaint: a new hash, or a scroll reset while the hash stayed the same.
bool pb_text_take(const PbTextContent &content);

// Shows a local message (setup, pairing, update), one line per '\n'. Clears the
// page hash and the scroll boxes so the next server text repaints.
void pb_text_show_message(const std::string &text);

// Snapshot of the current page model, used to restore a page when an OTA
// attempt fails after the update screen replaced it.
struct PbTextSnapshot {
  std::vector<std::string> lines;
  std::vector<PbTextScrollBox> boxes;
  std::string hash;
};

PbTextSnapshot pb_text_snapshot();
void pb_text_restore(const PbTextSnapshot &snapshot);

// Current local text hash used for GET /api/device/text?shown=.
std::string pb_text_shown_hash();

bool pb_text_has_scroll();
uint32_t pb_text_scroll_wait_ms();
bool pb_text_scroll_tick();

// The cols characters a row shows now as UTF-8, padded to cols columns.
std::string pb_text_row(int row, int cols);
// Maps the UTF-8 characters Paperboy keeps for charset hd44780 to the A00 ROM
// codes or the CGRAM slots of ADR 0155.
std::string pb_hd44780(const std::string &s);
// Wraps a local message to cols columns and rows lines.
std::vector<std::string> pb_text_wrap_message(const std::string &text, int cols, int rows);
int pb_text_columns(const std::string &s);
