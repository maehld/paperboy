// Per-device motion wake setting in NVS and the one-shot suppression across
// deep sleep (issue #815).
#pragma once

bool motion_wake_enabled();
bool motion_wake_set_enabled(bool enabled);

// Records the reason of this boot. A motion wake disarms motion wake for the
// next sleep until local input or another wake reason arrives.
void motion_wake_note_boot(const char *reason);
void motion_wake_note_input();
bool motion_wake_should_arm();
