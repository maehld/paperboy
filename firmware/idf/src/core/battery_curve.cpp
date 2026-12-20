#include "battery_curve.h"

float battery_percent_e10xx(float volts) {
  // Seeed's E10xx single-cell LiPo curve (firmware/esphome/e1001.yaml and
  // e1003.yaml), linearly interpolated and clamped to 0..100.
  static const float curve[][2] = {
      {3.27f, 0.f},   {3.30f, 5.f},   {3.41f, 10.f}, {3.49f, 20.f},
      {3.58f, 30.f},  {3.68f, 40.f},  {3.75f, 50.f}, {3.80f, 60.f},
      {3.85f, 70.f},  {3.91f, 80.f},  {3.96f, 90.f}, {4.15f, 100.f},
  };
  const int n = static_cast<int>(sizeof(curve) / sizeof(curve[0]));
  if (volts >= curve[n - 1][0]) {
    return curve[n - 1][1];
  }
  if (volts <= curve[0][0]) {
    return curve[0][1];
  }
  for (int i = 1; i < n; i++) {
    if (volts <= curve[i][0]) {
      const float v0 = curve[i - 1][0];
      const float p0 = curve[i - 1][1];
      return p0 + (curve[i][1] - p0) * (volts - v0) / (curve[i][0] - v0);
    }
  }
  return 100.0f;
}
