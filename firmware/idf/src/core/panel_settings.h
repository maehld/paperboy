// Per-device panel settings in NVS (ADR 0087, ADR 0239): data polarity and
// separate Gray4 and mono waveforms.
#pragma once

#include "panel.h"

PanelSettings panel_settings_load();
bool panel_settings_save(const PanelSettings &settings);
