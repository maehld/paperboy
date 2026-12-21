#include "text.h"

#include <algorithm>
#include <cstring>

#include <cJSON.h>

#include "proto.h"

namespace {

std::vector<std::string> g_lines;
std::string g_hash;
std::vector<PbTextScrollBox> g_boxes;

int int_item(cJSON *object, const char *key, int fallback) {
  cJSON *item = cJSON_GetObjectItemCaseSensitive(object, key);
  return cJSON_IsNumber(item) ? item->valueint : fallback;
}

std::string string_item(cJSON *object, const char *key, const char *fallback) {
  cJSON *item = cJSON_GetObjectItemCaseSensitive(object, key);
  if (cJSON_IsString(item) && item->valuestring != nullptr) {
    return item->valuestring;
  }
  return fallback;
}

PbTextDirection parse_direction(const std::string &name) {
  if (name == "vertical") {
    return PbTextDirection::Vertical;
  }
  if (name == "both") {
    return PbTextDirection::Both;
  }
  return PbTextDirection::Horizontal;
}

void push_strings(cJSON *array, std::vector<std::string> &out) {
  if (!cJSON_IsArray(array)) {
    return;
  }
  for (cJSON *item = array->child; item != nullptr; item = item->next) {
    out.push_back(cJSON_IsString(item) && item->valuestring != nullptr ? item->valuestring : std::string());
  }
}

void reset_scroll() {
  const uint32_t now = pb_millis();
  for (auto &box : g_boxes) {
    box.offset = 0;
    box.next_ms = now + box.step_ms;
  }
}

}  // namespace

bool pb_text_parse(cJSON *text, PbTextContent &out) {
  out = PbTextContent();
  if (!cJSON_IsObject(text)) {
    return false;
  }
  cJSON *hash = cJSON_GetObjectItemCaseSensitive(text, "hash");
  if (!cJSON_IsString(hash) || hash->valuestring == nullptr || hash->valuestring[0] == 0) {
    return false;
  }
  out.hash = hash->valuestring;
  cJSON *changed = cJSON_GetObjectItemCaseSensitive(text, "scroll_changed");
  out.scroll_changed = cJSON_IsBool(changed) && cJSON_IsTrue(changed);
  push_strings(cJSON_GetObjectItemCaseSensitive(text, "lines"), out.lines);

  cJSON *scrolls = cJSON_GetObjectItemCaseSensitive(text, "scrolls");
  if (cJSON_IsArray(scrolls)) {
    for (cJSON *item = scrolls->child; item != nullptr; item = item->next) {
      if (!cJSON_IsObject(item)) {
        continue;
      }
      PbTextScrollBox box;
      box.row = int_item(item, "row", 0);
      box.col = int_item(item, "col", 0);
      box.width = int_item(item, "width", 0);
      box.height = int_item(item, "height", 1);
      if (box.row < 0 || box.col < 0 || box.width < 1 || box.height < 1) {
        continue;
      }
      box.step_ms = static_cast<uint32_t>(std::max(50, int_item(item, "step_ms", 300)));
      box.direction = parse_direction(string_item(item, "direction", "horizontal"));
      box.align = string_item(item, "align", "left");
      push_strings(cJSON_GetObjectItemCaseSensitive(item, "text"), box.lines);
      push_strings(cJSON_GetObjectItemCaseSensitive(item, "window"), box.window);
      if (!box.lines.empty()) {
        out.scrolls.push_back(std::move(box));
      }
    }
  } else {
    // Older servers send one full line per scrolling row and no step (ADR 0092).
    cJSON *legacy = cJSON_GetObjectItemCaseSensitive(text, "scroll");
    if (cJSON_IsArray(legacy)) {
      int row = 0;
      for (cJSON *item = legacy->child; item != nullptr; item = item->next, row++) {
        if (!cJSON_IsString(item) || item->valuestring == nullptr) {
          continue;
        }
        const std::string full = item->valuestring;
        if (full.empty()) {
          continue;
        }
        PbTextScrollBox box;
        box.row = row;
        box.col = 0;
        box.width = row < static_cast<int>(out.lines.size())
                        ? std::max(1, pb_text_columns(out.lines[row]))
                        : std::max(1, pb_text_columns(full));
        box.height = 1;
        box.step_ms = 300;
        box.direction = PbTextDirection::Horizontal;
        box.align = "left";
        box.lines.push_back(full);
        if (row < static_cast<int>(out.lines.size())) {
          box.window.push_back(out.lines[row]);
        }
        out.scrolls.push_back(std::move(box));
      }
    }
  }
  return true;
}

bool pb_text_take(const PbTextContent &content) {
  if (content.hash.empty()) {
    return false;
  }
  if (content.hash == g_hash) {
    if (content.scroll_changed && !g_boxes.empty()) {
      reset_scroll();
      return true;
    }
    return false;
  }
  std::vector<PbTextScrollBox> boxes = content.scrolls;
  // The same boxes keep their offset and phase; a moved or resized box starts
  // over, like a changed scroll text.
  bool same = boxes.size() == g_boxes.size();
  if (same) {
    for (size_t i = 0; i < boxes.size(); i++) {
      const PbTextScrollBox &old = g_boxes[i];
      if (old.row != boxes[i].row || old.col != boxes[i].col || old.width != boxes[i].width ||
          old.height != boxes[i].height || old.direction != boxes[i].direction ||
          old.lines.size() != boxes[i].lines.size()) {
        same = false;
        break;
      }
    }
  }
  const uint32_t now = pb_millis();
  for (size_t i = 0; i < boxes.size(); i++) {
    if (!content.scroll_changed && same) {
      boxes[i].offset = g_boxes[i].offset;
      boxes[i].next_ms = g_boxes[i].next_ms;
    } else {
      boxes[i].offset = 0;
      boxes[i].next_ms = now + boxes[i].step_ms;
    }
  }
  g_lines = content.lines;
  g_boxes = std::move(boxes);
  g_hash = content.hash;
  pb_remember(content.hash);
  return true;
}

void pb_text_show_message(const std::string &text) {
  g_lines.clear();
  size_t start = 0;
  while (start <= text.size()) {
    const size_t end = text.find('\n', start);
    g_lines.push_back(text.substr(start, end == std::string::npos ? std::string::npos : end - start));
    if (end == std::string::npos) {
      break;
    }
    start = end + 1;
  }
  g_boxes.clear();
  g_hash.clear();
}

PbTextSnapshot pb_text_snapshot() { return PbTextSnapshot{g_lines, g_boxes, g_hash}; }

void pb_text_restore(const PbTextSnapshot &snapshot) {
  g_lines = snapshot.lines;
  g_boxes = snapshot.boxes;
  g_hash = snapshot.hash;
  if (!g_hash.empty()) {
    pb_remember(g_hash);
  } else {
    pb_clear_shown();
  }
}

std::string pb_text_shown_hash() { return g_hash; }

bool pb_text_has_scroll() { return !g_boxes.empty(); }

uint32_t pb_text_scroll_wait_ms() {
  if (g_boxes.empty()) {
    return 1000;
  }
  const uint32_t now = pb_millis();
  uint32_t wait = 60000;
  for (const auto &box : g_boxes) {
    const int32_t due = static_cast<int32_t>(box.next_ms - now);
    if (due <= 0) {
      return 1;
    }
    if (static_cast<uint32_t>(due) < wait) {
      wait = static_cast<uint32_t>(due);
    }
  }
  return wait;
}

bool pb_text_scroll_tick() {
  if (g_boxes.empty()) {
    return false;
  }
  const uint32_t now = pb_millis();
  bool moved = false;
  for (auto &box : g_boxes) {
    if (static_cast<int32_t>(box.next_ms - now) <= 0) {
      box.offset++;
      box.next_ms = now + box.step_ms;
      moved = true;
    }
  }
  return moved;
}

int pb_text_columns(const std::string &s) {
  int n = 0;
  for (size_t i = 0; i < s.size(); i++) {
    if ((static_cast<unsigned char>(s[i]) & 0xC0) != 0x80) {
      n++;
    }
  }
  return n;
}

namespace {

// pb_mid returns count characters of s starting at character start.
std::string text_mid(const std::string &s, int start, int count) {
  std::string out;
  int n = 0;
  for (size_t i = 0; i < s.size();) {
    size_t next = i + 1;
    while (next < s.size() && (static_cast<unsigned char>(s[next]) & 0xC0) == 0x80) {
      next++;
    }
    if (n >= start && n < start + count) {
      out.append(s, i, next - i);
    }
    n++;
    i = next;
    if (n >= start + count) {
      break;
    }
  }
  return out;
}

// text_pad fills a line up to cols characters so the LCD has no leftovers from
// the previous content; a longer line stays as it is.
std::string text_pad(const std::string &s, int cols) {
  std::string out = s;
  const int n = pb_text_columns(out);
  if (n < cols) {
    out.append(static_cast<size_t>(cols - n), ' ');
  }
  return out;
}

// text_replace_columns writes text into a display row at a character column
// and keeps the characters before and after the box.
std::string text_replace_columns(const std::string &line, int col, int width, const std::string &text) {
  const int n = pb_text_columns(line);
  std::string out = text_mid(line, 0, col);
  out += text_pad(text_mid(text, 0, width), width);
  const int end = col + width;
  if (end < n) {
    out += text_mid(line, end, n - end);
  }
  return out;
}

// text_align_to pads a line to the box width with the alignment the server
// sent; a longer line is cut. Decimal alignment falls back to right.
std::string text_align_to(const std::string &s, int width, const std::string &align) {
  const int n = pb_text_columns(s);
  if (n >= width) {
    return text_mid(s, 0, width);
  }
  const std::string gap(static_cast<size_t>(width - n), ' ');
  return align == "right" || align == "decimal" ? gap + s : s + gap;
}

// text_scroll_line returns the characters one line of a scrolling box shows
// now. Horizontal moves the window over the line, vertical moves the window
// down by lines, and both move vertically first and then horizontally.
std::string text_scroll_line(const PbTextScrollBox &box, int y, int width) {
  const int count = static_cast<int>(box.lines.size());
  int index = y;
  if (box.direction != PbTextDirection::Horizontal && count > 0) {
    index = static_cast<int>((box.offset + static_cast<uint32_t>(y)) % static_cast<uint32_t>(count));
  }
  const std::string line = index >= 0 && index < count ? box.lines[index] : "";
  const bool horizontal = box.direction == PbTextDirection::Horizontal || box.direction == PbTextDirection::Both;
  if (horizontal && pb_text_columns(line) > width) {
    // Two spaces separate the repetitions of the marquee.
    const std::string marquee = line + "  ";
    const int length = std::max(1, pb_text_columns(marquee));
    std::string out = text_mid(marquee, static_cast<int>(box.offset % static_cast<uint32_t>(length)), width);
    if (pb_text_columns(out) < width) {
      out += text_mid(marquee, 0, width - pb_text_columns(out));
    }
    return out;
  }
  if (box.direction == PbTextDirection::Horizontal && y < static_cast<int>(box.window.size())) {
    return text_pad(text_mid(box.window[y], 0, width), width);
  }
  return text_align_to(line, width, box.align);
}

}  // namespace

std::string pb_text_row(int row, int cols) {
  std::string line = row >= 0 && row < static_cast<int>(g_lines.size()) ? g_lines[row] : "";
  for (const auto &box : g_boxes) {
    if (row < box.row || row >= box.row + box.height) {
      continue;
    }
    line = text_replace_columns(line, box.col, box.width, text_scroll_line(box, row - box.row, box.width));
  }
  return text_pad(text_mid(line, 0, cols), cols);
}

std::string pb_hd44780(const std::string &s) {
  std::string out;
  for (size_t i = 0; i < s.size(); i++) {
    const unsigned char c = static_cast<unsigned char>(s[i]);
    if (c < 0x80) {
      out += static_cast<char>(c);
      continue;
    }
    const unsigned char n = i + 1 < s.size() ? static_cast<unsigned char>(s[i + 1]) : 0;
    const unsigned char n2 = i + 2 < s.size() ? static_cast<unsigned char>(s[i + 2]) : 0;
    char mapped = '?';
    if (c == 0xC3 && n == 0xA4) mapped = static_cast<char>(0xE1);       // ä
    else if (c == 0xC3 && n == 0xB6) mapped = static_cast<char>(0xEF);  // ö
    else if (c == 0xC3 && n == 0xBC) mapped = static_cast<char>(0xF5);  // ü
    else if (c == 0xC3 && n == 0x9F) mapped = static_cast<char>(0xE2);  // ß
    else if (c == 0xC2 && n == 0xB0) mapped = static_cast<char>(0xDF);  // °
    else if (c == 0xC2 && n == 0xB5) mapped = static_cast<char>(0xE4);  // µ
    // The A00 ROM has no capital umlauts: keep the base letter.
    else if (c == 0xC3 && n == 0x84) mapped = 'A';                      // Ä
    else if (c == 0xC3 && n == 0x96) mapped = 'O';                      // Ö
    else if (c == 0xC3 && n == 0x9C) mapped = 'U';                      // Ü
    // CGRAM slots 1-5 (ADR 0155).
    else if (c == 0xE2 && n == 0x86 && n2 == 0x90) mapped = static_cast<char>(0x01);  // ←
    else if (c == 0xE2 && n == 0x86 && n2 == 0x92) mapped = static_cast<char>(0x02);  // →
    else if (c == 0xE2 && n == 0x86 && n2 == 0x91) mapped = static_cast<char>(0x03);  // ↑
    else if (c == 0xE2 && n == 0x86 && n2 == 0x93) mapped = static_cast<char>(0x04);  // ↓
    else if (c == 0xE2 && n == 0x9C && n2 == 0x93) mapped = static_cast<char>(0x05);  // ✓
    out += mapped;
    // Skip the continuation bytes of this character.
    while (i + 1 < s.size() && (static_cast<unsigned char>(s[i + 1]) & 0xC0) == 0x80) {
      i++;
    }
  }
  return out;
}

std::vector<std::string> pb_text_wrap_message(const std::string &text, int cols, int rows) {
  if (cols < 1) {
    cols = 1;
  }
  std::vector<std::string> out;
  size_t start = 0;
  while (start <= text.size() && static_cast<int>(out.size()) < rows) {
    const size_t end = text.find('\n', start);
    const std::string raw = text.substr(start, end == std::string::npos ? std::string::npos : end - start);
    if (raw.empty()) {
      out.push_back("");
    } else {
      std::string current;
      size_t pos = 0;
      while (pos < raw.size() && static_cast<int>(out.size()) < rows) {
        while (pos < raw.size() && raw[pos] == ' ') {
          pos++;
        }
        if (pos >= raw.size()) {
          break;
        }
        size_t word_end = raw.find(' ', pos);
        if (word_end == std::string::npos) {
          word_end = raw.size();
        }
        std::string word = raw.substr(pos, word_end - pos);
        pos = word_end;
        while (pb_text_columns(word) > cols && static_cast<int>(out.size()) < rows) {
          const std::string head = text_mid(word, 0, cols);
          if (!current.empty()) {
            out.push_back(current);
            current.clear();
            if (static_cast<int>(out.size()) >= rows) {
              break;
            }
          }
          out.push_back(head);
          word = word.substr(head.size());
        }
        if (static_cast<int>(out.size()) >= rows) {
          break;
        }
        if (current.empty()) {
          current = word;
        } else if (pb_text_columns(current) + 1 + pb_text_columns(word) <= cols) {
          current += " " + word;
        } else {
          out.push_back(current);
          current = word;
        }
      }
      if (!current.empty() && static_cast<int>(out.size()) < rows) {
        out.push_back(current);
      }
    }
    if (end == std::string::npos) {
      break;
    }
    start = end + 1;
  }
  while (static_cast<int>(out.size()) < rows) {
    out.push_back("");
  }
  if (static_cast<int>(out.size()) > rows) {
    out.resize(static_cast<size_t>(rows));
  }
  return out;
}
