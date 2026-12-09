# evcc icons

The vector paths in `../icons_gen.go` are derived from
[@h2d2/shopicons](https://www.npmjs.com/package/@h2d2/shopicons) 1.9.1
(Apache-2.0). The package's license is in `LICENSE`.

| Icon | Shopicons file |
|---|---|
| `sun` | `SVG/Regular/Shopicons_Regular_Sun.svg` |
| `grid` | `SVG/Regular/Shopicons_Regular_PowerSupply.svg` |
| `battery` | `SVG/Regular/Shopicons_Regular_BatteryHalf.svg` |
| `home` | `SVG/Regular/Shopicons_Regular_Home.svg` |
| `car` | `SVG/Regular/Shopicons_Regular_Car1.svg` |
| `hub` | `SVG/Filled/Shopicons_Filled_Lightning.svg` |

Regenerate from the repository root:

	go run ./scripts/shopicons/main.go
