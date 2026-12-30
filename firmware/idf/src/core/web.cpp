#include "web.h"

#include <atomic>
#include <cmath>
#include <cstdio>
#include <cstring>
#include <string>
#include <vector>

#include <esp_http_server.h>
#include <esp_log.h>
#include <esp_random.h>

#include "board.h"
#include "captive.h"
#include "display.h"
#include "motion_wake.h"
#include "net.h"
#include "ota_keys.h"
#include "proto.h"
#include "provision.h"
#include "sensors.h"
#include "text_panel_settings.h"
#include "touch.h"
#include "touch_wake.h"
#include "version.h"
#include "web_auth.h"

namespace {

constexpr const char *TAG = "web";
constexpr size_t MAX_FORM = 1024;
constexpr uint32_t HTTP_BODY_TIMEOUT_MS = 5000U;
constexpr size_t MAX_URL_LEN = 200;

httpd_handle_t g_server = nullptr;
std::atomic<uint32_t> g_last_activity_ms {0};
std::atomic<bool> g_sleep_request {false};
std::atomic<bool> g_signal_request {false};
std::atomic<bool> g_restart_request {false};
std::atomic<bool> g_reset_request {false};
char g_csrf_token[PB_WEB_CSRF_TOKEN_LEN + 1] = {};

void note_http_activity() { g_last_activity_ms.store(pb_millis()); }

std::string html_escape(const std::string &in) {
  std::string out;
  out.reserve(in.size() + 16);
  for (char c : in) {
    switch (c) {
      case '&':
        out += "&amp;";
        break;
      case '<':
        out += "&lt;";
        break;
      case '>':
        out += "&gt;";
        break;
      case '"':
        out += "&quot;";
        break;
      case '\'':
        out += "&#39;";
        break;
      default:
        out += c;
        break;
    }
  }
  return out;
}

int hex_value(char c) {
  if (c >= '0' && c <= '9') {
    return c - '0';
  }
  if (c >= 'a' && c <= 'f') {
    return c - 'a' + 10;
  }
  if (c >= 'A' && c <= 'F') {
    return c - 'A' + 10;
  }
  return -1;
}

std::string url_decode(const std::string &in) {
  std::string out;
  out.reserve(in.size());
  for (size_t i = 0; i < in.size(); i++) {
    const char c = in[i];
    if (c == '+') {
      out += ' ';
    } else if (c == '%' && i + 2 < in.size()) {
      const int hi = hex_value(in[i + 1]);
      const int lo = hex_value(in[i + 2]);
      if (hi >= 0 && lo >= 0) {
        out += static_cast<char>((hi << 4) | lo);
        i += 2;
      } else {
        out += c;
      }
    } else {
      out += c;
    }
  }
  return out;
}

bool form_field(const std::string &body, const std::string &key, std::string &out) {
  out.clear();
  size_t pos = 0;
  while (pos <= body.size()) {
    size_t amp = body.find('&', pos);
    if (amp == std::string::npos) {
      amp = body.size();
    }
    const std::string pair = body.substr(pos, amp - pos);
    const size_t eq = pair.find('=');
    const std::string name = url_decode(eq == std::string::npos ? pair : pair.substr(0, eq));
    if (name == key) {
      out = url_decode(eq == std::string::npos ? std::string() : pair.substr(eq + 1));
      return true;
    }
    pos = amp + 1;
  }
  return false;
}

std::string trim_copy(const std::string &s) {
  size_t a = 0;
  while (a < s.size() && (s[a] == ' ' || s[a] == '\t' || s[a] == '\r' || s[a] == '\n')) {
    a++;
  }
  size_t b = s.size();
  while (b > a && (s[b - 1] == ' ' || s[b - 1] == '\t' || s[b - 1] == '\r' || s[b - 1] == '\n')) {
    b--;
  }
  return s.substr(a, b - a);
}

#if BOARD_TEXT_DISPLAY
bool parse_gpio_field(const std::string &text, uint8_t &out) {
  if (text.empty() || text.size() > 3) {
    return false;
  }
  unsigned value = 0;
  for (char c : text) {
    if (c < '0' || c > '9') {
      return false;
    }
    value = value * 10U + static_cast<unsigned>(c - '0');
    if (value > 255U) {
      return false;
    }
  }
  out = static_cast<uint8_t>(value);
  return true;
}

bool parse_i2c_address_field(const std::string &text, uint8_t &out) {
  if (text.size() < 3 || text.size() > 4 || text[0] != '0' || (text[1] != 'x' && text[1] != 'X')) {
    return false;
  }
  unsigned value = 0;
  for (size_t i = 2; i < text.size(); i++) {
    const int digit = hex_value(text[i]);
    if (digit < 0) {
      return false;
    }
    value = value * 16U + static_cast<unsigned>(digit);
  }
  if (value > 0x7FU) {
    return false;
  }
  out = static_cast<uint8_t>(value);
  return true;
}
#endif

bool get_request_header(httpd_req_t *req, const char *name, std::string &out) {
  out.clear();
  const size_t len = httpd_req_get_hdr_value_len(req, name);
  if (len == 0 || len > 255) {
    return false;
  }
  char buf[256] = {};
  if (httpd_req_get_hdr_value_str(req, name, buf, len + 1) != ESP_OK) {
    return false;
  }
  out.assign(buf, len);
  return true;
}

std::string normalize_authority(const std::string &value) {
  std::string out = trim_copy(value);
  for (char &c : out) {
    if (c >= 'A' && c <= 'Z') {
      c = static_cast<char>(c - 'A' + 'a');
    }
  }
  if (out.size() > 3 && out.compare(out.size() - 3, 3, ":80") == 0) {
    out.resize(out.size() - 3);
  }
  return out;
}

std::string authority_from_url(const std::string &url) {
  size_t start = 0;
  const size_t scheme = url.find("://");
  if (scheme != std::string::npos) {
    start = scheme + 3;
  }
  const size_t end = url.find_first_of("/?#", start);
  std::string authority = url.substr(start, end == std::string::npos ? std::string::npos : end - start);
  const size_t at = authority.rfind('@');
  if (at != std::string::npos) {
    authority = authority.substr(at + 1);
  }
  return normalize_authority(authority);
}

bool same_origin_request(httpd_req_t *req) {
  std::string host;
  if (!get_request_header(req, "Host", host)) {
    return false;
  }
  const std::string target = normalize_authority(host);
  if (target.empty()) {
    return false;
  }
  std::string fetch_site;
  if (get_request_header(req, "Sec-Fetch-Site", fetch_site) && fetch_site == "cross-site") {
    return false;
  }
  std::string origin;
  if (get_request_header(req, "Origin", origin)) {
    if (origin == "null") {
      return false;
    }
    return authority_from_url(origin) == target;
  }
  std::string referer;
  if (get_request_header(req, "Referer", referer)) {
    return authority_from_url(referer) == target;
  }
  return false;
}

void ensure_csrf_token() {
  if (g_csrf_token[0] != 0) {
    return;
  }
  uint8_t bytes[PB_WEB_CSRF_BYTES] = {};
  size_t pos = 0;
  while (pos < sizeof(bytes)) {
    uint32_t word = esp_random();
    for (size_t i = 0; i < 4 && pos < sizeof(bytes); i++) {
      bytes[pos++] = static_cast<uint8_t>(word & 0xFFU);
      word >>= 8;
    }
  }
  pb_web_csrf_token_format(bytes, g_csrf_token);
}

std::string csrf_field_html() {
  return std::string("<input type=\"hidden\" name=\"csrf\" value=\"") + g_csrf_token + "\">";
}

std::string web_code_field_html() {
  return "<label class=\"field\"><span class=\"field-label\">Device web code</span>"
         "<input class=\"mono\" name=\"web_code\" type=\"text\" maxlength=\"8\" "
         "autocomplete=\"off\" autocapitalize=\"characters\" spellcheck=\"false\" required></label>";
}

bool csrf_token_ok(httpd_req_t *req, const std::string &body) {
  if (g_csrf_token[0] == 0) {
    return false;
  }
  std::string token;
  if (!form_field(body, "csrf", token) && !get_request_header(req, "X-Paperboy-CSRF", token)) {
    return false;
  }
  return pb_web_csrf_token_matches(g_csrf_token, token.c_str());
}

bool admin_auth_ok(httpd_req_t *req) {
  std::string header;
  if (!get_request_header(req, "Authorization", header)) {
    return false;
  }
  char password[128] = {};
  if (!pb_web_basic_password(header.c_str(), password, sizeof(password))) {
    return false;
  }
  const Provision prov = provision_get();
  return pb_web_admin_code_matches(prov.web_code.c_str(), password);
}

bool admin_or_form_code_ok(httpd_req_t *req, const std::string &body) {
  if (admin_auth_ok(req)) {
    return true;
  }
  std::string code;
  if (!form_field(body, "web_code", code)) {
    return false;
  }
  const Provision prov = provision_get();
  return pb_web_admin_code_matches(prov.web_code.c_str(), code.c_str());
}

bool valid_paperboy_url(const std::string &raw, std::string &out) {
  out = trim_copy(raw);
  if (out.empty() || out.size() > MAX_URL_LEN) {
    return false;
  }
  size_t host_start = 0;
  if (out.rfind("http://", 0) == 0) {
    host_start = 7;
  } else if (out.rfind("https://", 0) == 0) {
    host_start = 8;
  } else {
    return false;
  }
  if (host_start >= out.size()) {
    return false;
  }
  for (char c : out) {
    const unsigned char u = static_cast<unsigned char>(c);
    if (u <= 0x20 || u == 0x7f) {
      return false;
    }
  }
  const char first = out[host_start];
  if (first == '/' || first == '?' || first == '#' || first == ':') {
    return false;
  }
  if (out.find_first_of("?#", host_start) != std::string::npos) {
    return false;
  }
  const size_t host_end = out.find_first_of("/?#", host_start);
  if (host_end == host_start) {
    return false;
  }
  return true;
}

enum class BodyResult { Ok, TooLarge, Timeout, BadRequest };

BodyResult read_form_body(httpd_req_t *req, std::string &body) {
  body.clear();
  if (req->content_len == 0) {
    return BodyResult::Ok;
  }
  if (req->content_len > MAX_FORM) {
    return BodyResult::TooLarge;
  }
  char buf[MAX_FORM + 1] = {};
  size_t received = 0;
  const uint32_t start = pb_millis();
  while (received < req->content_len) {
    if (pb_millis() - start >= HTTP_BODY_TIMEOUT_MS) {
      return BodyResult::Timeout;
    }
    const int n = httpd_req_recv(req, buf + received, req->content_len - received);
    if (n == HTTPD_SOCK_ERR_TIMEOUT) {
      continue;
    }
    if (n <= 0) {
      return BodyResult::BadRequest;
    }
    received += static_cast<size_t>(n);
  }
  body.assign(buf, received);
  return BodyResult::Ok;
}

constexpr const char *DEVICE_CSS = R"CSS(:root{color-scheme:light dark;--pb-bg:light-dark(#f6f4ef,#1a1917);--pb-surface:light-dark(#ffffff,#232220);--pb-surface-sunken:light-dark(#efebe3,#171716);--pb-surface-hover:light-dark(#e7e2d8,#2c2a26);--pb-ink:light-dark(#16181c,#eceae3);--pb-ink-muted:light-dark(#5f6268,#a7a29a);--pb-ink-faint:light-dark(#6f6a61,#928d84);--pb-hairline:light-dark(#dcd8cf,#3a3731);--pb-hairline-strong:light-dark(#c6c0b4,#4e4a42);--pb-accent:light-dark(#1b4d8f,#7fa9e0);--pb-accent-hover:light-dark(#163e73,#a8c4f0);--pb-error:light-dark(#a8291e,#f08a80);--pb-error-bg:light-dark(#fbedeb,#2b1817);--pb-error-border:light-dark(#c97066,#7a3a34);--pb-font-body:system-ui,-apple-system,"Segoe UI",sans-serif;--pb-font-mono:ui-monospace,"Go Mono",Consolas,monospace;--pb-text-xs:.8125rem;--pb-text-sm:.875rem;--pb-text-md:.9375rem;--pb-text-lg:1.5rem;--pb-space-1:.25rem;--pb-space-2:.5rem;--pb-space-3:.75rem;--pb-space-4:1rem;--pb-space-5:1.5rem;--pb-radius-sm:4px;--pb-radius-md:6px;--pb-radius-lg:8px;--pb-motion:120ms}
*{box-sizing:border-box}
html{background:var(--pb-bg)}
body{margin:0;background:var(--pb-bg);color:var(--pb-ink);font:var(--pb-text-md)/1.5 var(--pb-font-body);-webkit-text-size-adjust:100%}
main.page{width:100%;max-width:46rem;margin:0 auto;padding:var(--pb-space-4)}
.masthead{margin:0 0 var(--pb-space-4)}
.eyebrow{margin:0 0 var(--pb-space-1);color:var(--pb-ink-muted);font-size:var(--pb-text-xs);letter-spacing:.06em;text-transform:uppercase}
h1{margin:0 0 var(--pb-space-2);font-size:var(--pb-text-lg);line-height:1.25;letter-spacing:-.01em}
h2{margin:0 0 var(--pb-space-3);font-size:1.0625rem;line-height:1.3}
.card{margin:0 0 var(--pb-space-4);padding:var(--pb-space-4);background:var(--pb-surface);border:1px solid var(--pb-hairline);border-radius:var(--pb-radius-lg)}
.card p{margin:0 0 var(--pb-space-3)}
.card p:last-child{margin-bottom:0}
.sub{margin:0;color:var(--pb-ink-muted);font-size:var(--pb-text-sm)}
.field{display:flex;flex-direction:column;gap:var(--pb-space-1);margin:0 0 var(--pb-space-3)}
.field-label{color:var(--pb-ink-muted);font-size:var(--pb-text-sm)}
code,.mono{font-family:var(--pb-font-mono);font-variant-numeric:tabular-nums;overflow-wrap:anywhere}
input,select{width:100%;min-height:2.5rem;padding:.5rem .75rem;font:inherit;color:var(--pb-ink);background:var(--pb-surface);border:1px solid var(--pb-hairline-strong);border-radius:var(--pb-radius-sm)}
input::placeholder{color:var(--pb-ink-faint)}
input[type=checkbox]{width:auto;min-height:0}
.check{display:flex;align-items:flex-start;gap:var(--pb-space-2);font-size:var(--pb-text-sm)}
.actions{display:flex;flex-wrap:wrap;gap:var(--pb-space-2);margin-top:var(--pb-space-4)}
.btn{display:inline-flex;align-items:center;justify-content:center;width:100%;min-height:2.5rem;padding:.5rem 1rem;font:inherit;font-size:var(--pb-text-sm);font-weight:600;color:var(--pb-ink);background:var(--pb-surface);border:1px solid var(--pb-hairline-strong);border-radius:var(--pb-radius-md);cursor:pointer;transition:background var(--pb-motion),border-color var(--pb-motion)}
.btn:hover{background:var(--pb-surface-hover)}
.btn.primary{color:var(--pb-surface);background:var(--pb-accent);border-color:var(--pb-accent)}
.btn.primary:hover{background:var(--pb-accent-hover);border-color:var(--pb-accent-hover)}
.btn.danger{color:var(--pb-error);border-color:var(--pb-error-border)}
.btn.danger:hover{background:var(--pb-error-bg)}
:focus-visible{outline:2px solid var(--pb-accent);outline-offset:2px}
a{color:var(--pb-accent);text-underline-offset:2px}
a:hover{color:var(--pb-accent-hover)}
.diag{width:100%;display:block;border-collapse:collapse;font-size:var(--pb-text-sm)}
.diag tbody,.diag tr,.diag th,.diag td{display:block}
.diag tr{padding:var(--pb-space-2) 0;border-bottom:1px solid var(--pb-hairline)}
.diag tr:last-child{border-bottom:0}
.diag th{padding:0;color:var(--pb-ink-muted);font-size:var(--pb-text-xs);font-weight:500;text-align:left}
.diag td{padding:var(--pb-space-1) 0 0;font-family:var(--pb-font-mono);font-variant-numeric:tabular-nums;overflow-wrap:anywhere}
pre.log{margin:0;padding:var(--pb-space-3);background:var(--pb-surface-sunken);border:1px solid var(--pb-hairline);border-radius:var(--pb-radius-sm);font-family:var(--pb-font-mono);font-size:var(--pb-text-xs);line-height:1.5;font-variant-numeric:tabular-nums;white-space:pre-wrap;overflow-wrap:anywhere}
@media(min-width:40rem){main.page{padding:var(--pb-space-5)}.masthead{margin-bottom:var(--pb-space-5)}.card{padding:var(--pb-space-5)}.actions .btn{width:auto}.diag{display:table}.diag tbody{display:table-row-group}.diag tr{display:table-row;padding:0}.diag th,.diag td{display:table-cell;padding:.5rem .25rem;border-bottom:1px solid var(--pb-hairline);vertical-align:top}.diag th{width:12rem}.diag tr:last-child th,.diag tr:last-child td{border-bottom:0}})CSS";

std::string page_head(const char *title, const char *heading, const std::string &lead = std::string()) {
  std::string html =
      "<!doctype html><html lang=\"en\"><head><meta charset=\"utf-8\">"
      "<meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">"
      "<meta name=\"color-scheme\" content=\"light dark\"><title>";
  html += html_escape(title);
  html += "</title><style>";
  html += DEVICE_CSS;
  html += "</style></head><body><main class=\"page\"><header class=\"masthead\">"
          "<p class=\"eyebrow\">Paperboy</p><h1>";
  html += html_escape(heading);
  html += "</h1>";
  html += lead;
  html += "</header>";
  return html;
}

std::string page_foot() { return "</main></body></html>"; }

std::string simple_page(const char *title, const char *heading, const std::string &body_html) {
  return page_head(title, heading) + "<section class=\"card\">" + body_html + "</section>" + page_foot();
}

esp_err_t send_html_page(httpd_req_t *req, const char *status, const char *title, const char *heading,
                         const std::string &body_html) {
  const std::string html = simple_page(title, heading, body_html);
  if (status != nullptr) {
    httpd_resp_set_status(req, status);
  }
  httpd_resp_set_type(req, "text/html; charset=utf-8");
  httpd_resp_set_hdr(req, "Cache-Control", "no-store");
  return httpd_resp_send(req, html.c_str(), html.size());
}

esp_err_t send_body_error(httpd_req_t *req, BodyResult result) {
  if (result == BodyResult::TooLarge) {
    return send_html_page(req, "413 Payload Too Large", "Form too large", "Form too large",
                          "<p>Form too large</p>");
  }
  if (result == BodyResult::Timeout) {
    return send_html_page(req, "408 Request Timeout", "Request timeout", "Request timeout",
                          "<p>Request timeout</p>");
  }
  return send_html_page(req, "400 Bad Request", "Bad request", "Bad request", "<p>Bad request</p>");
}

esp_err_t send_save_failure(httpd_req_t *req, const std::string &message) {
  return send_html_page(req, "500 Internal Server Error", "Save failed", "Save failed",
                        "<p>" + html_escape(message) + "</p>");
}

esp_err_t send_forbidden(httpd_req_t *req) {
  return send_html_page(req, "403 Forbidden", "Forbidden", "Forbidden", "<p>Request rejected</p>");
}

esp_err_t send_unauthorized(httpd_req_t *req) {
  httpd_resp_set_hdr(req, "WWW-Authenticate", "Basic realm=\"Paperboy device\", charset=\"UTF-8\"");
  return send_html_page(req, "401 Unauthorized", "Authentication required", "Authentication required",
                        "<p>Enter the device web code.</p>");
}

esp_err_t send_portal_code_error(httpd_req_t *req) {
  return send_html_page(req, "403 Forbidden", "Device web code", "Device web code",
                        "<p>The device web code is missing or wrong. Enter the code shown on the device.</p>");
}

std::string panel_form_html() {
  if (!display_panel_settings_supported()) {
    return std::string();
  }
  const PanelSettings settings = display_panel_settings();
  const bool gray4_otp = settings.gray4_lut_mode == PanelLutMode::Otp;
  const bool mono_otp = settings.mono_lut_mode == PanelLutMode::Otp;
  return "<section class=\"card\"><h2>Display settings</h2>"
         "<form method=\"post\" action=\"/panel\">" +
         csrf_field_html() +
         "<label class=\"field\"><span class=\"field-label\">Invert colors</span>"
         "<span class=\"check\"><input type=\"checkbox\" name=\"invert\" value=\"1\"" +
         std::string(settings.invert_colors ? " checked" : "") +
         "></span></label>"
         "<label class=\"field\"><span class=\"field-label\">Gray4 waveform</span>"
         "<select name=\"gray4_lut\"><option value=\"register\"" +
         std::string(gray4_otp ? "" : " selected") +
         ">Register grayscale LUT</option><option value=\"otp\"" +
         std::string(gray4_otp ? " selected" : "") +
         ">Panel OTP grayscale</option></select></label>"
         "<label class=\"field\"><span class=\"field-label\">Mono waveform</span>"
         "<select name=\"mono_lut\"><option value=\"register\"" +
         std::string(mono_otp ? "" : " selected") +
         ">Register binary LUT</option><option value=\"otp\"" +
         std::string(mono_otp ? " selected" : "") +
         ">Panel OTP waveform</option></select></label>"
         "<div class=\"actions\"><button class=\"btn primary\" type=\"submit\">Apply display settings</button></div>"
         "</form></section>";
}

std::string text_panel_form_html() {
#if BOARD_TEXT_DISPLAY
  const TextPanelSettings settings = text_panel_settings_load();
  char address[8];
  std::snprintf(address, sizeof(address), "0x%02X", static_cast<unsigned>(settings.address));
  return "<section class=\"card\"><h2>Display settings</h2>"
         "<form method=\"post\" action=\"/display\">" +
         csrf_field_html() +
         "<label class=\"field\"><span class=\"field-label\">I2C SDA GPIO</span>"
         "<input type=\"number\" name=\"sda\" min=\"0\" max=\"33\" value=\"" +
         std::to_string(static_cast<unsigned>(settings.sda)) + "\"></label>"
         "<label class=\"field\"><span class=\"field-label\">I2C SCL GPIO</span>"
         "<input type=\"number\" name=\"scl\" min=\"0\" max=\"33\" value=\"" +
         std::to_string(static_cast<unsigned>(settings.scl)) + "\"></label>"
         "<label class=\"field\"><span class=\"field-label\">I2C address</span>"
         "<input class=\"mono\" name=\"address\" type=\"text\" maxlength=\"4\" value=\"" +
         std::string(address) + "\"></label>"
         "<div class=\"actions\"><button class=\"btn primary\" type=\"submit\">Apply display settings</button></div>"
         "</form></section>";
#else
  return std::string();
#endif
}

std::string wake_form_html() {
  const bool touch = touch_supported();
  const bool motion = board_motion_wake_supported();
  if (!touch && !motion) {
    return std::string();
  }
  std::string html = "<section class=\"card\"><h2>Wake settings</h2>"
                     "<form method=\"post\" action=\"/wake\">" +
                     csrf_field_html();
  if (touch) {
    html += "<label class=\"field\"><span class=\"field-label\">Wake on touch</span>"
            "<span class=\"check\"><input type=\"checkbox\" name=\"touch_wake\" value=\"1\"" +
            std::string(touch_wake_enabled() ? " checked" : "") +
            "></span></label>";
  }
  if (motion) {
    html += "<label class=\"field\"><span class=\"field-label\">Wake on motion</span>"
            "<span class=\"check\"><input type=\"checkbox\" name=\"motion_wake\" value=\"1\"" +
            std::string(motion_wake_enabled() ? " checked" : "") +
            "></span></label>";
  }
  html += "<div class=\"actions\"><button class=\"btn primary\" type=\"submit\">Save wake settings</button></div>"
          "</form></section>";
  return html;
}

std::string url_form_html(const std::string &current_url, bool primary = true,
                          bool include_web_code = false) {
  const std::string button = primary ? "<button class=\"btn primary\" type=\"submit\">Save Paperboy URL</button>"
                                     : "<button class=\"btn\" type=\"submit\">Save Paperboy URL</button>";
  return "<section class=\"card\"><h2>Paperboy URL</h2>"
         "<form method=\"post\" action=\"/url\">" +
         csrf_field_html() + (include_web_code ? web_code_field_html() : std::string()) +
         "<label class=\"field\"><span class=\"field-label\">Paperboy base URL</span>"
         "<input class=\"mono\" name=\"url\" type=\"text\" maxlength=\"200\" value=\"" +
         html_escape(current_url) + "\"></label>"
         "<div class=\"actions\">" + button + "</div>"
         "</form></section>";
}

std::string portal_page() {
  const Provision prov = provision_get();
  std::string html = page_head(
      "Paperboy setup", "Paperboy setup",
      "<p class=\"sub\">Device <code>" + html_escape(captive_ssid()) + "</code> (<code>" +
          html_escape(pb_mac_pretty()) + "</code>)</p>");
  html += "<section class=\"card\"><h2>Wi-Fi</h2>"
          "<form method=\"post\" action=\"/save\">" +
          csrf_field_html() +
          "<label class=\"field\"><span class=\"field-label\">Wi-Fi SSID</span>"
          "<input name=\"ssid\" list=\"networks\" maxlength=\"32\" required></label>";
  const std::vector<NetScanEntry> networks = net_scan_wifi();
  if (!networks.empty()) {
    html += "<datalist id=\"networks\">";
    for (const auto &entry : networks) {
      html += "<option value=\"" + html_escape(entry.ssid) + "\">";
      if (entry.auth) {
        html += " (secured)";
      }
      html += "</option>";
    }
    html += "</datalist>";
  }
  html += "<label class=\"field\"><span class=\"field-label\">Password</span>"
          "<input type=\"password\" name=\"password\" maxlength=\"64\"></label>" +
          web_code_field_html() +
          "<div class=\"actions\"><button class=\"btn primary\" type=\"submit\">Save and connect</button></div>"
          "</form></section>";
  html += url_form_html(prov.url, false, true);
  if (!prov.url.empty()) {
    html += "<p class=\"sub\">Current URL: <code>" + html_escape(prov.url) + "</code></p>";
  }
  html += page_foot();
  return html;
}

#if !BOARD_TEXT_DISPLAY
std::string battery_text(const PbBattery &b) {
  std::string text;
  char buf[64];
  if (b.has_volts) {
    std::snprintf(buf, sizeof(buf), "%.2f V", static_cast<double>(b.volts));
    text += buf;
  }
  if (b.has_percent) {
    if (!text.empty()) text += ", ";
    std::snprintf(buf, sizeof(buf), "%.0f %%", static_cast<double>(b.percent));
    text += buf;
  }
  if (b.has_mah) {
    if (!text.empty()) text += ", ";
    std::snprintf(buf, sizeof(buf), "%.1f mAh", static_cast<double>(b.mah));
    text += buf;
  }
  if (b.has_ma) {
    if (!text.empty()) text += ", ";
    std::snprintf(buf, sizeof(buf), "%.1f mA", static_cast<double>(b.ma));
    text += buf;
  }
  if (b.charging >= 0) {
    if (!text.empty()) text += ", ";
    text += b.charging ? "charging" : "not charging";
  }
  return text.empty() ? "not available" : text;
}
#endif

std::string diagnostics_html() {
  const Provision prov = provision_get();
  const bool connected = net_connected();
  std::string ip = "not connected";
  if (connected) {
    ip = net_ip();
    if (ip.empty()) ip = "not connected";
  } else if (captive_active()) {
    ip = net_portal_ip() + " (setup hotspot)";
  }
#if !BOARD_TEXT_DISPLAY
  const PbBattery battery = sensors_read_battery();
  float temperature = NAN;
  float humidity = NAN;
  const bool room_ok = sensors_read_sht40(temperature, humidity);
#endif

  std::string html = "<section class=\"card\"><h2>Diagnostics</h2><table class=\"diag\"><tbody>";
  auto row = [&html](const char *name, const std::string &value) {
    html += "<tr><th>" + html_escape(name) + "</th><td>" + html_escape(value) + "</td></tr>";
  };
  row("Firmware", PAPERBOY_FW_VERSION);
  row("Family", PB_FIRMWARE_FAMILY);
  std::string trusted_keys;
  for (size_t i = 0; i < PB_OTA_KEY_COUNT; i++) {
    if (!trusted_keys.empty()) {
      trusted_keys += ", ";
    }
    trusted_keys += PB_OTA_KEYS[i].key_id;
  }
  row("Trusted OTA keys", trusted_keys.empty() ? "(none)" : trusted_keys);
  row("Hardware", std::string(PAPERBOY_HARDWARE) + " (" + std::to_string(BOARD_WIDTH) + " x " +
                      std::to_string(BOARD_HEIGHT) + (BOARD_TEXT_DISPLAY ? " chars)" : ")"));
#if BOARD_TEXT_DISPLAY
  const TextPanelSettings lcd = text_panel_settings_load();
  char lcd_address[8];
  std::snprintf(lcd_address, sizeof(lcd_address), "0x%02X", static_cast<unsigned>(lcd.address));
  row("Display I2C", "SDA GPIO" + std::to_string(static_cast<unsigned>(lcd.sda)) + ", SCL GPIO" +
                         std::to_string(static_cast<unsigned>(lcd.scl)) + ", address " + lcd_address);
  row("Display", display_ready() ? "ready" : "not responding");
#endif
  row("MAC", pb_mac_pretty());
  row("IP", ip);
  row("Wi-Fi SSID", prov.wifi_ssid.empty() ? "(not configured)" : prov.wifi_ssid);
  if (connected) {
    row("Wi-Fi RSSI", std::to_string(net_rssi()) + " dBm");
  } else {
    row("Wi-Fi RSSI", "not connected");
  }
#if !BOARD_TEXT_DISPLAY
  row("Battery", battery_text(battery));
  if (room_ok) {
    char buf[64];
    std::snprintf(buf, sizeof(buf), "%.1f C, %.0f %%", static_cast<double>(temperature),
                  static_cast<double>(humidity));
    row("Temperature / humidity", buf);
  } else {
    row("Temperature / humidity", "not available");
  }
#endif
  const std::string pair_code = pb_pair_code();
  if (!pair_code.empty()) {
    row("Pairing code", pair_code);
  }
  if (touch_supported()) {
    row("Touch wake", touch_wake_enabled() ? "enabled" : "disabled");
  }
  if (board_motion_wake_supported()) {
    row("Motion wake", motion_wake_enabled() ? "enabled" : "disabled");
  }
  row("Boot reason", pb_reset_reason());
  html += "</tbody></table></section><section class=\"card\"><h2>Log ring</h2><pre class=\"log\">";
  const std::vector<PbLogEntry> entries = pb_log_entries();
  if (entries.empty()) {
    html += "(empty)";
  } else {
    for (const auto &entry : entries) {
      const char *level = entry.level == PB_LOG_WARN ? "warn" : (entry.level == PB_LOG_ERROR ? "error" : "info");
      std::string time_text = entry.time == 0 ? std::string("-") : std::to_string(entry.time);
      html += "#" + std::to_string(entry.id) + " " + time_text + " " + level + " " +
              html_escape(entry.message) + "\n";
    }
  }
  html += "</pre></section>";
  return html;
}

std::string device_page() {
  const Provision prov = provision_get();
  std::string html = page_head(
      "Paperboy device", "Paperboy device",
      "<p class=\"sub\">MAC <code>" + html_escape(pb_mac_pretty()) + "</code></p>");
  html += url_form_html(prov.url);
  html += panel_form_html();
  html += text_panel_form_html();
  html += wake_form_html();
  html += "<section class=\"card\"><h2>Device Actions</h2>"
          "<form method=\"post\" action=\"/sleep\">" +
          csrf_field_html() +
          "<div class=\"actions\">";
#if !BOARD_TEXT_DISPLAY
  html += "<button class=\"btn\" type=\"submit\">Sleep now</button>";
#endif
  html += "<button class=\"btn\" type=\"submit\" formaction=\"/signal\">Signal</button>"
          "<button class=\"btn\" type=\"submit\" formaction=\"/restart\">Restart</button>"
          "<button class=\"btn danger\" type=\"submit\" formaction=\"/reset\" "
          "onclick=\"return confirm('Erase all settings and return to setup?')\">"
          "Factory reset</button>"
          "</div></form></section>";
  html += "<section class=\"card\"><h2>Wi-Fi</h2><p>Configured network: <code>";
  html += prov.wifi_ssid.empty() ? std::string("(not configured)") : html_escape(prov.wifi_ssid);
  html += "</code></p><form method=\"post\" action=\"/wifi/forget\">" +
          csrf_field_html() +
          "<div class=\"actions\"><button class=\"btn danger\" type=\"submit\">Forget Wi-Fi and open setup</button></div>"
          "</form></section>";
  html += diagnostics_html();
  html += page_foot();
  return html;
}

esp_err_t root_handler(httpd_req_t *req) {
  note_http_activity();
  const std::string html = captive_active() ? portal_page() : device_page();
  httpd_resp_set_type(req, "text/html; charset=utf-8");
  httpd_resp_set_hdr(req, "Cache-Control", "no-store");
  return httpd_resp_send(req, html.c_str(), html.size());
}

esp_err_t save_wifi_handler(httpd_req_t *req) {
  note_http_activity();
  if (!same_origin_request(req)) {
    return send_forbidden(req);
  }
  std::string body;
  const BodyResult body_result = read_form_body(req, body);
  if (body_result != BodyResult::Ok) {
    return send_body_error(req, body_result);
  }
  if (!admin_or_form_code_ok(req, body)) {
    return captive_active() ? send_portal_code_error(req) : send_unauthorized(req);
  }
  if (!csrf_token_ok(req, body)) {
    return send_forbidden(req);
  }
  if (!captive_active()) {
    return send_html_page(req, "404 Not Found", "Not found", "Not found", "<p>Not found</p>");
  }
  std::string ssid;
  std::string password;
  if (!form_field(body, "ssid", ssid) || !form_field(body, "password", password) || ssid.empty() ||
      ssid.size() > 32 || password.size() > 64) {
    return send_html_page(req, "400 Bad Request", "Invalid Wi-Fi settings", "Invalid Wi-Fi settings",
                          "<p>SSID or password is invalid</p>");
  }
  if (!provision_set_wifi(ssid, password, false)) {
    return send_save_failure(req, "Could not save Wi-Fi settings to NVS.");
  }
  const esp_err_t err =
      send_html_page(req, nullptr, "Paperboy setup", "Saved",
                     "<p>Paperboy connects to " + html_escape(ssid) + " and retries the device setup.</p>");
  ESP_LOGI(TAG, "captive portal saved Wi-Fi %s", ssid.c_str());
  provision_notify_changed();
  return err;
}

esp_err_t save_url_handler(httpd_req_t *req) {
  note_http_activity();
  if (!same_origin_request(req)) {
    return send_forbidden(req);
  }
  std::string body;
  const BodyResult body_result = read_form_body(req, body);
  if (body_result != BodyResult::Ok) {
    return send_body_error(req, body_result);
  }
  if (!admin_or_form_code_ok(req, body)) {
    return captive_active() ? send_portal_code_error(req) : send_unauthorized(req);
  }
  if (!csrf_token_ok(req, body)) {
    return send_forbidden(req);
  }
  std::string raw_url;
  std::string url;
  if (!form_field(body, "url", raw_url) || !valid_paperboy_url(raw_url, url)) {
    return send_html_page(
        req, "400 Bad Request", "Invalid URL", "Invalid Paperboy URL",
        "<p>Enter an http:// or https:// URL without spaces, query or fragment.</p>");
  }
  if (!provision_set_url(url, false)) {
    return send_save_failure(req, "Could not save the Paperboy URL to NVS.");
  }
  httpd_resp_set_status(req, "303 See Other");
  httpd_resp_set_hdr(req, "Location", "/");
  const esp_err_t err = httpd_resp_send(req, nullptr, 0);
  ESP_LOGI(TAG, "device web UI saved Paperboy URL %s", url.c_str());
  provision_notify_changed();
  return err;
}

esp_err_t save_panel_handler(httpd_req_t *req) {
  note_http_activity();
  if (!same_origin_request(req)) {
    return send_forbidden(req);
  }
  std::string body;
  const BodyResult body_result = read_form_body(req, body);
  if (body_result != BodyResult::Ok) {
    return send_body_error(req, body_result);
  }
  if (!admin_auth_ok(req)) {
    return send_unauthorized(req);
  }
  if (!csrf_token_ok(req, body)) {
    return send_forbidden(req);
  }
  if (!display_panel_settings_supported()) {
    return send_html_page(req, "404 Not Found", "Not found", "Not found", "<p>Not found</p>");
  }
  std::string invert_value;
  const bool invert = form_field(body, "invert", invert_value) && !invert_value.empty() &&
                      invert_value != "0";
  std::string gray4_lut;
  std::string mono_lut;
  if (!form_field(body, "gray4_lut", gray4_lut) || !form_field(body, "mono_lut", mono_lut) ||
      (gray4_lut != "otp" && gray4_lut != "register") ||
      (mono_lut != "otp" && mono_lut != "register")) {
    return send_html_page(req, "400 Bad Request", "Invalid display settings", "Invalid display settings",
                          "<p>Choose valid Gray4 and mono waveforms.</p>");
  }
  PanelSettings settings;
  settings.invert_colors = invert;
  settings.gray4_lut_mode = gray4_lut == "otp" ? PanelLutMode::Otp : PanelLutMode::Register;
  settings.mono_lut_mode = mono_lut == "otp" ? PanelLutMode::Otp : PanelLutMode::Register;
  if (!display_save_panel_settings(settings)) {
    return send_save_failure(req, "Could not save display settings to NVS.");
  }
  httpd_resp_set_status(req, "303 See Other");
  httpd_resp_set_hdr(req, "Location", "/");
  const esp_err_t err = httpd_resp_send(req, nullptr, 0);
  ESP_LOGI(TAG, "device web UI saved display settings invert=%d gray4=%s mono=%s",
           settings.invert_colors ? 1 : 0, gray4_lut.c_str(), mono_lut.c_str());
  return err;
}

esp_err_t save_text_panel_handler(httpd_req_t *req) {
  note_http_activity();
  if (!same_origin_request(req)) {
    return send_forbidden(req);
  }
  std::string body;
  const BodyResult body_result = read_form_body(req, body);
  if (body_result != BodyResult::Ok) {
    return send_body_error(req, body_result);
  }
  if (!admin_auth_ok(req)) {
    return send_unauthorized(req);
  }
  if (!csrf_token_ok(req, body)) {
    return send_forbidden(req);
  }
#if BOARD_TEXT_DISPLAY
  std::string sda_text;
  std::string scl_text;
  std::string address_text;
  TextPanelSettings settings = text_panel_settings_defaults();
  if (!form_field(body, "sda", sda_text) || !form_field(body, "scl", scl_text) ||
      !form_field(body, "address", address_text) || !parse_gpio_field(sda_text, settings.sda) ||
      !parse_gpio_field(scl_text, settings.scl) ||
      !parse_i2c_address_field(address_text, settings.address) || !text_panel_settings_valid(settings)) {
    return send_html_page(
        req, "400 Bad Request", "Invalid display settings", "Invalid display settings",
        "<p>Use output GPIOs 4, 5, 13, 14 and 16 to 33, two different pins, and a 7-bit I2C address such as 0x27.</p>");
  }
  if (!display_save_text_panel_settings(settings)) {
    return send_save_failure(req, "Could not save display settings to NVS.");
  }
  httpd_resp_set_status(req, "303 See Other");
  httpd_resp_set_hdr(req, "Location", "/");
  const esp_err_t err = httpd_resp_send(req, nullptr, 0);
  ESP_LOGI(TAG, "device web UI saved display I2C settings sda=GPIO%u scl=GPIO%u address=0x%02X",
           static_cast<unsigned>(settings.sda), static_cast<unsigned>(settings.scl), settings.address);
  return err;
#else
  return send_html_page(req, "404 Not Found", "Not found", "Not found", "<p>Not found</p>");
#endif
}

esp_err_t save_wake_handler(httpd_req_t *req) {
  note_http_activity();
  if (!same_origin_request(req)) {
    return send_forbidden(req);
  }
  std::string body;
  const BodyResult body_result = read_form_body(req, body);
  if (body_result != BodyResult::Ok) {
    return send_body_error(req, body_result);
  }
  if (!admin_auth_ok(req)) {
    return send_unauthorized(req);
  }
  if (!csrf_token_ok(req, body)) {
    return send_forbidden(req);
  }
  const bool touch = touch_supported();
  const bool motion = board_motion_wake_supported();
  if (!touch && !motion) {
    return send_html_page(req, "404 Not Found", "Not found", "Not found", "<p>Not found</p>");
  }
  int touch_wake = -1;
  int motion_wake = -1;
  if (touch) {
    std::string wake_value;
    const bool wake = form_field(body, "touch_wake", wake_value) && !wake_value.empty() && wake_value != "0";
    if (!touch_wake_set_enabled(wake)) {
      return send_save_failure(req, "Could not save touch wake setting to NVS.");
    }
    touch_wake = wake ? 1 : 0;
  }
  if (motion) {
    std::string wake_value;
    const bool wake = form_field(body, "motion_wake", wake_value) && !wake_value.empty() && wake_value != "0";
    if (!motion_wake_set_enabled(wake)) {
      return send_save_failure(req, "Could not save motion wake setting to NVS.");
    }
    motion_wake = wake ? 1 : 0;
  }
  httpd_resp_set_status(req, "303 See Other");
  httpd_resp_set_hdr(req, "Location", "/");
  const esp_err_t err = httpd_resp_send(req, nullptr, 0);
  ESP_LOGI(TAG, "device web UI saved wake settings touch=%d motion=%d", touch_wake, motion_wake);
  return err;
}

esp_err_t forget_wifi_handler(httpd_req_t *req) {
  note_http_activity();
  if (!same_origin_request(req)) {
    return send_forbidden(req);
  }
  std::string body;
  const BodyResult body_result = read_form_body(req, body);
  if (body_result != BodyResult::Ok) {
    return send_body_error(req, body_result);
  }
  if (!admin_auth_ok(req)) {
    return send_unauthorized(req);
  }
  if (!csrf_token_ok(req, body)) {
    return send_forbidden(req);
  }
  if (!provision_clear_wifi(false)) {
    return send_save_failure(req, "Could not clear Wi-Fi settings in NVS.");
  }
  const std::string ip = html_escape(net_portal_ip());
  const esp_err_t err = send_html_page(
      req, nullptr, "Wi-Fi forgotten", "Wi-Fi forgotten",
      "<p>Join the setup hotspot <code>" + html_escape(captive_ssid()) +
          "</code> and open <a href=\"http://" + ip + "/\">http://" + ip + "/</a>.</p>");
  ESP_LOGI(TAG, "device web UI cleared Wi-Fi settings");
  net_disconnect_station();
  provision_notify_changed();
  return err;
}

esp_err_t sleep_now_handler(httpd_req_t *req) {
  note_http_activity();
  if (!same_origin_request(req)) {
    return send_forbidden(req);
  }
  std::string body;
  const BodyResult body_result = read_form_body(req, body);
  if (body_result != BodyResult::Ok) {
    return send_body_error(req, body_result);
  }
  if (!admin_auth_ok(req)) {
    return send_unauthorized(req);
  }
  if (!csrf_token_ok(req, body)) {
    return send_forbidden(req);
  }
  const esp_err_t err = send_html_page(req, nullptr, "Paperboy device", "Sleeping",
                                       "<p>The device is entering deep sleep now.</p>");
  g_sleep_request.store(true);
  ESP_LOGI(TAG, "deep sleep requested from device web UI");
  return err;
}

esp_err_t signal_handler(httpd_req_t *req) {
  note_http_activity();
  if (!same_origin_request(req)) {
    return send_forbidden(req);
  }
  std::string body;
  const BodyResult body_result = read_form_body(req, body);
  if (body_result != BodyResult::Ok) {
    return send_body_error(req, body_result);
  }
  if (!admin_auth_ok(req)) {
    return send_unauthorized(req);
  }
  if (!csrf_token_ok(req, body)) {
    return send_forbidden(req);
  }
  const esp_err_t err = send_html_page(req, nullptr, "Paperboy device", "Signal",
                                       "<p>The device is signaling now.</p>");
  g_signal_request.store(true);
  ESP_LOGI(TAG, "signal requested from device web UI");
  return err;
}

esp_err_t restart_handler(httpd_req_t *req) {
  note_http_activity();
  if (!same_origin_request(req)) {
    return send_forbidden(req);
  }
  std::string body;
  const BodyResult body_result = read_form_body(req, body);
  if (body_result != BodyResult::Ok) {
    return send_body_error(req, body_result);
  }
  if (!admin_auth_ok(req)) {
    return send_unauthorized(req);
  }
  if (!csrf_token_ok(req, body)) {
    return send_forbidden(req);
  }
  const esp_err_t err = send_html_page(req, nullptr, "Paperboy device", "Restarting",
                                       "<p>The device is restarting now.</p>");
  g_restart_request.store(true);
  ESP_LOGI(TAG, "restart requested from device web UI");
  return err;
}

esp_err_t reset_handler(httpd_req_t *req) {
  note_http_activity();
  if (!same_origin_request(req)) {
    return send_forbidden(req);
  }
  std::string body;
  const BodyResult body_result = read_form_body(req, body);
  if (body_result != BodyResult::Ok) {
    return send_body_error(req, body_result);
  }
  if (!admin_auth_ok(req)) {
    return send_unauthorized(req);
  }
  if (!csrf_token_ok(req, body)) {
    return send_forbidden(req);
  }
  const esp_err_t err = send_html_page(req, nullptr, "Paperboy device", "Factory reset",
                                       "<p>The device is clearing its settings and restarting now.</p>");
  g_reset_request.store(true);
  ESP_LOGI(TAG, "factory reset requested from device web UI");
  return err;
}

esp_err_t redirect_handler(httpd_req_t *req) {
  note_http_activity();
  if (captive_active()) {
    const std::string location = "http://" + net_portal_ip() + "/";
    httpd_resp_set_status(req, "302 Found");
    httpd_resp_set_hdr(req, "Location", location.c_str());
    return httpd_resp_send(req, nullptr, 0);
  }
  return send_html_page(req, "404 Not Found", "Not found", "Not found", "<p>Not found</p>");
}

}  // namespace

void web_start() {
  if (g_server != nullptr) {
    return;
  }
  ensure_csrf_token();
  httpd_config_t config = HTTPD_DEFAULT_CONFIG();
  config.server_port = 80;
  config.stack_size = 10240;
  config.lru_purge_enable = true;
  config.max_uri_handlers = 14;
  config.uri_match_fn = httpd_uri_match_wildcard;
  if (httpd_start(&g_server, &config) != ESP_OK) {
    ESP_LOGW(TAG, "device web server start failed");
    g_server = nullptr;
    return;
  }
  const httpd_uri_t root_uri = {"/", HTTP_GET, root_handler, nullptr};
  const httpd_uri_t portal_save_uri = {"/save", HTTP_POST, save_wifi_handler, nullptr};
  const httpd_uri_t url_save_uri = {"/url", HTTP_POST, save_url_handler, nullptr};
  const httpd_uri_t panel_save_uri = {"/panel", HTTP_POST, save_panel_handler, nullptr};
  const httpd_uri_t display_save_uri = {"/display", HTTP_POST, save_text_panel_handler, nullptr};
  const httpd_uri_t wake_save_uri = {"/wake", HTTP_POST, save_wake_handler, nullptr};
  const httpd_uri_t sleep_uri = {"/sleep", HTTP_POST, sleep_now_handler, nullptr};
  const httpd_uri_t signal_uri = {"/signal", HTTP_POST, signal_handler, nullptr};
  const httpd_uri_t restart_uri = {"/restart", HTTP_POST, restart_handler, nullptr};
  const httpd_uri_t reset_uri = {"/reset", HTTP_POST, reset_handler, nullptr};
  const httpd_uri_t forget_uri = {"/wifi/forget", HTTP_POST, forget_wifi_handler, nullptr};
  const httpd_uri_t redirect_uri = {"/*", HTTP_GET, redirect_handler, nullptr};
  httpd_register_uri_handler(g_server, &root_uri);
  httpd_register_uri_handler(g_server, &portal_save_uri);
  httpd_register_uri_handler(g_server, &url_save_uri);
  httpd_register_uri_handler(g_server, &panel_save_uri);
  httpd_register_uri_handler(g_server, &display_save_uri);
  httpd_register_uri_handler(g_server, &wake_save_uri);
  httpd_register_uri_handler(g_server, &sleep_uri);
  httpd_register_uri_handler(g_server, &signal_uri);
  httpd_register_uri_handler(g_server, &restart_uri);
  httpd_register_uri_handler(g_server, &reset_uri);
  httpd_register_uri_handler(g_server, &forget_uri);
  httpd_register_uri_handler(g_server, &redirect_uri);
  ESP_LOGI(TAG, "device web UI on port 80");
}

void web_stop() {
  if (g_server == nullptr) {
    return;
  }
  httpd_stop(g_server);
  g_server = nullptr;
  ESP_LOGI(TAG, "device web UI stopped");
}

uint32_t web_last_activity_ms() { return g_last_activity_ms.load(); }

bool web_take_sleep_request() { return g_sleep_request.exchange(false); }

bool web_take_signal_request() { return g_signal_request.exchange(false); }

bool web_take_restart_request() { return g_restart_request.exchange(false); }

bool web_take_reset_request() { return g_reset_request.exchange(false); }
