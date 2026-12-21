#include "touch_engine.h"

#include <cstdint>

#include <esp_log.h>

#include "board.h"
#include "proto.h"

namespace {

constexpr const char *TAG = "touch";
constexpr int SWIPE_PX = 48;
constexpr uint32_t TAP_MAX_MS = 800;
constexpr uint32_t STALE_MS = 10000;

bool g_down = false;
uint32_t g_last_ms = 0;
uint32_t g_start_ms = 0;
int g_start_x = 0;
int g_start_y = 0;
int g_page_x = 0;
int g_page_y = 0;
int g_swipe = 0;
bool g_moved = false;

// paperboy.h pb_touch_page: turn compiled-orientation coordinates into page
// coordinates with the server's relative rotation (ADR 0102).
void touch_page(int x, int y, int width, int height, int &page_x, int &page_y) {
  page_x = x;
  page_y = y;
  switch (pb_get_rotation()) {
    case 90:
      page_x = y;
      page_y = width - 1 - x;
      break;
    case 180:
      page_x = width - 1 - x;
      page_y = height - 1 - y;
      break;
    case 270:
      page_x = height - 1 - y;
      page_y = x;
      break;
    default:
      break;
  }
}

void contact_begin(int x, int y) {
  const uint32_t now = pb_millis();
  g_down = true;
  g_last_ms = now;
  g_start_ms = now;
  g_moved = false;
  g_swipe = 0;
  int page_x, page_y;
  touch_page(x, y, BOARD_WIDTH, BOARD_HEIGHT, page_x, page_y);
  g_start_x = page_x;
  g_start_y = page_y;
  g_page_x = page_x;
  g_page_y = page_y;
}

void contact_update(int x, int y) {
  const uint32_t now = pb_millis();
  g_last_ms = now;
  int page_x, page_y;
  touch_page(x, y, BOARD_WIDTH, BOARD_HEIGHT, page_x, page_y);
  g_page_x = page_x;
  g_page_y = page_y;
  const int dx = page_x - g_start_x;
  const int dy = page_y - g_start_y;
  const int adx = dx < 0 ? -dx : dx;
  const int ady = dy < 0 ? -dy : dy;
  if (adx >= SWIPE_PX && adx > ady) {
    g_moved = true;
    if (g_swipe == 0) {
      g_swipe = dx < 0 ? -1 : 1;
    }
  } else if (adx >= SWIPE_PX || ady >= SWIPE_PX) {
    g_moved = true;
  }
}

}  // namespace

void touch_engine_point(uint16_t display_x, uint16_t display_y) {
  if (!g_down) {
    contact_begin(display_x, display_y);
  } else {
    contact_update(display_x, display_y);
  }
}

bool touch_engine_release() {
  if (!g_down) {
    return false;
  }
  const uint32_t now = pb_millis();
  g_down = false;
  const bool expired = now - g_last_ms >= STALE_MS;
  const bool swipe = !expired && g_swipe != 0;
  const int direction = g_swipe;
  const bool tap = !expired && !swipe && !g_moved && now - g_start_ms <= TAP_MAX_MS;
  g_swipe = 0;
  g_moved = false;
  if (!swipe && !tap) {
    return false;
  }
  if (swipe) {
    const char *dir = direction < 0 ? "left" : "right";
    ESP_LOGI(TAG, "swipe %s", dir);
    return pb_swipe_event(dir);
  }
  const bool queued = pb_touch_event(g_page_x, g_page_y);
  ESP_LOGI(TAG, "touch x=%d y=%d (page %dx%d, rotation %d)", g_page_x, g_page_y,
           pb_get_rotation() == 90 || pb_get_rotation() == 270 ? BOARD_HEIGHT : BOARD_WIDTH,
           pb_get_rotation() == 90 || pb_get_rotation() == 270 ? BOARD_WIDTH : BOARD_HEIGHT,
           pb_get_rotation());
  return queued;
}

void touch_engine_cancel() {
  g_down = false;
  g_swipe = 0;
  g_moved = false;
}

void touch_engine_tick() {
  if (g_down && pb_millis() - g_last_ms >= STALE_MS) {
    touch_engine_cancel();
  }
}
