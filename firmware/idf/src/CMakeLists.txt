# Select the board layer at compile time. extra_env.py derives the board
# directory from the same -DPAPERBOY_BOARD_* build flag that selects the board
# config in board.h, so only the chosen board's sources build.
set(PAPERBOY_BOARD "$ENV{PAPERBOY_BOARD}")
if(PAPERBOY_BOARD STREQUAL "e1001")
    set(BOARD_SOURCES
        "boards/e1001/board.cpp"
        "boards/e1001/panel.cpp"
        "boards/e1001/sensors.cpp"
        "boards/e1001/touch.cpp"
    )
elseif(PAPERBOY_BOARD STREQUAL "e1003")
    set(BOARD_SOURCES
        "boards/e1003/board.cpp"
        "boards/e1003/panel.cpp"
        "boards/e1003/sensors.cpp"
        "boards/e1003/touch.cpp"
    )
elseif(PAPERBOY_BOARD STREQUAL "sticky")
    set(BOARD_SOURCES
        "boards/sticky/board.cpp"
        "boards/sticky/imu.cpp"
        "boards/sticky/panel.cpp"
        "boards/sticky/sensors.cpp"
        "boards/sticky/touch.cpp"
    )
elseif(PAPERBOY_BOARD STREQUAL "esp32-lcd2004")
    set(BOARD_SOURCES
        "boards/esp32-lcd2004/board.cpp"
        "boards/esp32-lcd2004/panel.cpp"
        "boards/esp32-lcd2004/sensors.cpp"
        "boards/esp32-lcd2004/touch.cpp"
    )
else()
    message(FATAL_ERROR "unknown PAPERBOY_BOARD '$ENV{PAPERBOY_BOARD}'")
endif()

if(PAPERBOY_BOARD STREQUAL "esp32-lcd2004")
    set(DISPLAY_SOURCES "text_display.cpp")
else()
    set(DISPLAY_SOURCES "display.cpp")
endif()

if(PAPERBOY_BOARD STREQUAL "esp32-lcd2004")
    set(TEXT_PANEL_SOURCES "core/text_panel_settings.cpp")
else()
    set(TEXT_PANEL_SOURCES "")
endif()

idf_component_register(
    SRCS
        "main.cpp"
        ${DISPLAY_SOURCES}
        "core/battery_curve.cpp"
        "core/captive.cpp"
        "core/cycle.cpp"
        "core/ed25519.cpp"
        "core/improv.cpp"
        "core/motion_wake.cpp"
        "core/net.cpp"
        "core/ota.cpp"
        "core/ota_confirm.cpp"
        "core/ota_manifest.cpp"
        "core/ota_rules.cpp"
        "core/panel_settings.cpp"
        "core/proto.cpp"
        "core/provision.cpp"
        "core/qoi.cpp"
        "core/reset_policy.cpp"
        "core/retry_policy.cpp"
        "core/sht4x.cpp"
        "core/sleep_wake.cpp"
        "core/text.cpp"
        "core/touch_engine.cpp"
        "core/touch_wake.cpp"
        "core/web.cpp"
        "core/web_auth.cpp"
        "core/wifi_credentials.cpp"
        ${TEXT_PANEL_SOURCES}
        ${BOARD_SOURCES}
    INCLUDE_DIRS
        "."
        "core"
    REQUIRES
        app_update
        bq27220
        debug_logging
        esp_adc
        esp_driver_gpio
        esp_driver_i2c
        esp_driver_ledc
        esp_driver_spi
        esp_driver_uart
        esp_http_client
        esp_http_server
        esp_netif
        esp_timer
        esp_wifi
        freertos
        gt911
        json
        lwip
        mbedtls
        nvs_flash
        seeed_epaper
        spi_flash
)
