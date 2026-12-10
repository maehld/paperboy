# Shopicons

The vector paths in `../icons_gen.go` are derived from
[@h2d2/shopicons](https://www.npmjs.com/package/@h2d2/shopicons) 1.9.1
(Apache-2.0). The package's license is in `LICENSE`.

The evcc plugin and the built-in plugin draw them through `sdk/shopicons`.

| Icon | Shopicons file |
|---|---|
| `sun` | `SVG/Regular/Shopicons_Regular_Sun.svg` |
| `grid` | `SVG/Regular/Shopicons_Regular_PowerSupply.svg` |
| `home` | `SVG/Regular/Shopicons_Regular_Home.svg` |
| `car` | `SVG/Regular/Shopicons_Regular_Car1.svg` |
| `hub` | `SVG/Filled/Shopicons_Filled_Lightning.svg` |
| `battery-empty` | `SVG/Regular/Shopicons_Regular_BatteryEmpty.svg` |
| `battery-quarter` | `SVG/Regular/Shopicons_Regular_BatteryQuarter.svg` |
| `battery-half` | `SVG/Regular/Shopicons_Regular_BatteryHalf.svg` |
| `battery-three-quarters` | `SVG/Regular/Shopicons_Regular_BatteryThreeQuarters.svg` |
| `battery-full` | `SVG/Regular/Shopicons_Regular_BatteryFull.svg` |
| `battery-charge` | `SVG/Regular/Shopicons_Regular_BatteryCharge.svg` |
| `battery-discharge` | `SVG/Regular/Shopicons_Regular_BatteryDischarge.svg` |

Regenerate from the repository root:

	go run ./scripts/shopicons/main.go
