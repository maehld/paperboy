// Per-device panel settings in NVS (ADR 0087): data polarity and LUT mode.
#pragma once

#include "panel.h"

PanelSettings panel_settings_load();
bool panel_settings_save(const PanelSettings &settings);
