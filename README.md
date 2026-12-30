<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/logo/paperboy-lockup-inverted.svg">
    <img src="docs/logo/paperboy-lockup.svg" alt="Paperboy" width="320">
  </picture>
</p>

# Paperboy

Paperboy is a display service for ePaper displays and text displays. It runs on your computer, composes pages and sends them to the displays in your network.

A page is a split layout of cells, and each cell shows a widget. An image display type may put a status bar above or below the page, so the bar can use a flatter scale than the page ([ADR 0167](docs/adr/0167-a-header-band-outside-the-page-grid.md), [0168](docs/adr/0168-a-header-band-per-display-type.md), [0195](docs/adr/0195-a-status-bar-above-or-below-the-grid.md)). Every widget comes from a plugin: a long-running program that draws the widget in the exact size of its cell ([ADR 0049](docs/adr/0049-plugin-widgets.md), [0261](docs/adr/0261-a-split-layout-for-image-pages.md)). Paperboy composes the page, selects it for each device with a plan and delivers it over the device API ([ADR 0042](docs/adr/0042-device-protocol.md)). The devices run the Paperboy firmware on ESP-IDF ([ADR 0232](docs/adr/0232-own-idf-firmware-family.md)) with deep sleep, so a battery device wakes up only for its next sync.

```text
Plugin (calendar, weather, …) ◀──JSON lines on stdin/stdout──▶ paperboy ◀──POST /api/device/sync── Display (Paperboy firmware)
```

## Quick start

1. Create the instance directory with the fixed layout ([ADR 0183](docs/adr/0183-a-role-based-instance-layout-and-the-v3-migration.md)): `config/` with `paperboy.yaml`, `displays/`, `pages/`, `plans/`, `devices/` and one file per plugin under `plugins/`; `state/`, `bin/` and `cache/` follow at the first start and download.
2. Configure `config/paperboy.yaml`: copy `server/cmd/paperboy/paperboy.example.yaml` to `<instance>/config/paperboy.yaml` and create one `config/plugins/<name>.yaml` per plugin.
3. Add the display types: copy the files from `examples/displays` into `config/displays/`, or create them at `/ui/display-types` ([ADR 0071](docs/adr/0071-display-types-in-files-of-their-own.md)).
4. Add pages and a plan: copy files from `examples/pages` and `examples/plans` into `config/pages/` and `config/plans/`.
5. Add one device file under `config/devices/` for every display ([ADR 0070](docs/adr/0070-devices-in-their-own-files.md)). Copy `examples/devices/wohnzimmer.yaml`, or create the device in the editor. Set `plan: standard` in the device file, or assign the plan in the editor.
6. Put the plugins into `bin/`: unpack `paperboy-plugins-<os>-<arch>.zip` in `<instance>/bin/`; it creates `bin/plugins/`. The zip is attached to a plugin release; otherwise it is an artifact of the *Plugins* workflow. You can also run `./scripts/package-plugins.sh` to build the zip, or let Paperboy fetch the programs with a `download` section (see [Downloads](docs/releases.md#downloads)). The zip creates versioned programs such as `bin/plugins/weather-v1.4.0` ([ADR 0075](docs/adr/0075-plugin-versions.md)).
7. Start the server:
   ```sh
   go run ./server/cmd/paperboy -instance . -listen :8090
   # show a page without a device:
   curl -o page.png http://127.0.0.1:8090/api/preview/e1001/uebersicht
   ```
   You can also run Paperboy in a container (`Dockerfile`, `compose.example.yaml`). The image contains Paperboy only. Use the plugin zip that matches the container platform in the mounted instance directory. Without `timezone:` in the manifest, the image uses UTC unless its environment sets `TZ`.
8. Flash the Paperboy firmware ([ADR 0232](docs/adr/0232-own-idf-firmware-family.md), see [firmware/idf/README.md](firmware/idf/README.md)). The factory images for USB or browser flashing are in `paperboy-factory-firmware.zip`. The OTA images are in `paperboy-firmware.zip`, or Paperboy fetches them for you (see [Downloads](docs/releases.md#downloads)). Enter `http://<computer>:8090` as the Paperboy URL in the web UI of the device. The device registers with its MAC address. Paperboy rejects and logs an unknown MAC address.

The MAC address in a device file is the allow list. Paperboy shows an unknown device as unclaimed hardware in the devices tab. *Claim* asks first, then opens a new device file with the MAC prefilled ([ADR 0080](docs/adr/0080-device-state-per-mac.md)). Without a plan, a device shows a notice page.

## Documentation

The README gives the overview and the quick start. The details are in these pages:

| Page | Contents |
|---|---|
| [Setup](docs/setup.md) | instance directory, configuration, display types and devices |
| [Pages and plans](docs/content.md) | pages, text pages, plans and triggers |
| [Runtime](docs/runtime.md) | web UI, device API, intervals and power, battery warning, firmware updates, device logs and security |
| [Plugins](docs/plugins/README.md) | the plugin host and protocol, and the shipped plugins |
| [Releases and downloads](docs/releases.md) | release tags and assets, downloads, channels and cleanup |
| [Design](docs/design/README.md) | how the system works today, one document per area |
| [Development](docs/development.md) | build, versioning, workflows and the repository layout |
| [Glossary](docs/glossary.md) | the terms that all documents use |

## Licence

Paperboy is published under the [MIT licence](LICENSE). Third-party material keeps its own licence:

- The Weather Icons font in `plugins/cmd/weather/icons/` is under [SIL OFL 1.1](plugins/cmd/weather/icons/OFL.txt); the licence travels with the plugin zip.
- The Noto Emoji font in `sdk/render/` is under [SIL OFL 1.1](sdk/render/notoemoji-OFL.txt); the licence travels with the plugin zip and the container image.
- The operator UI vendors htmx 4.0.1 in `server/internal/paperboy/ui/vendor/` (0BSD, [ADR 0106](docs/adr/0106-self-updating-pages-with-htmx.md)). It is the only foreign JavaScript in the service.
- The firmware in `firmware/idf/` carries third-party drivers and helpers listed in [`firmware/idf/THIRD_PARTY.md`](firmware/idf/THIRD_PARTY.md). The bundled Go fonts (`sdk/render`) come with their own BSD-style licence.
- The examples and the plugin test fixtures are fictional; xkcd comics are CC BY-NC 2.5 and are fetched at runtime, never shipped.
