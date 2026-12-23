# myskoda plugin

Shows the state of a Škoda with a connected-vehicle subscription. It uses the [MyŠkoda Public API](https://public.api.connect.skoda-auto.cz/docs) or, for a shared vehicle, the unofficial account API of the MyŠkoda app ([ADR 0256](../adr/0256-a-myskoda-account-login-for-shared-vehicles.md)). The plugin reads the vehicle in the background, keeps the last answer in memory and sends a change event when a shown value moves.

The API returns a snapshot: every part carries its own `carCapturedTimestamp`, so the widget shows when the car last sent its data. Parts a vehicle does not support are absent, and a field without a usable value is omitted — the widgets show `–` or leave the line out instead of inventing a value.

## Screenshots

The example pages `auto` and `auto.lcd2004` show the car on an image display
and on a 20 × 4 character display:

![The car page](../images/plugins/myskoda/page-auto.png)

| `battery` | `charging` | `climate` | `card` |
|---|---|---|---|
| ![battery](../images/plugins/myskoda/battery.png) | ![charging](../images/plugins/myskoda/charging.png) | ![climate](../images/plugins/myskoda/climate.png) | ![card](../images/plugins/myskoda/card.png) |

| `profiles` | `location` | `car` |
|---|---|---|
| ![profiles](../images/plugins/myskoda/profiles.png) | ![location](../images/plugins/myskoda/location.png) | ![car](../images/plugins/myskoda/car.png) |

The `auto` text page on a 20 × 4 display:

```text
Auto                
Akku 71 %     249 km
Lädt         20,2 kW
Heizt        22,5 °C
```

## Configuration

```yaml
plugins:
  myskoda:
    config:
      api_key: ${SKODA_API_KEY}
      vin: TMBJB9NY5RF999999
      refresh: 1h
```

For a shared or rental vehicle that the account does not own, use the account
login instead:

```yaml
plugins:
  myskoda:
    config:
      email: ${SKODA_EMAIL}
      password: ${SKODA_PASSWORD}
      vin: TMBJB9NY5RF999999
      refresh: 1h
```

| Key | Description |
|---|---|
| `api_key` | API key created in the MyŠkoda app, bound to the vehicle. Required for the official API unless `email` and `password` are set. |
| `email` | MyŠkoda account e-mail, together with `password`, for the unofficial account API. |
| `password` | MyŠkoda account password for the unofficial account API, preferably via `${SKODA_PASSWORD}`. |
| `vin` | Required. Vehicle identification number, 17 characters. The API has no vehicle list. |
| `refresh` | Shortest interval between reads, default `1h`, at least `10m`; shorter values are raised to `10m` with one log line. The plugin reads only when a display needs the data ([ADR 0126](../adr/0126-a-schedule-event-for-plugin-demand.md)). |
| `base` | API base URL, default `https://public.api.connect.skoda-auto.cz` with `api_key` and `https://mysmob.api.connect.skoda-auto.cz` with `email` and `password`. |

**Shared vehicles:** the Public API only permits the main user of a vehicle. A rental or shared vehicle uses the unofficial account API of the MyŠkoda app. The plugin logs in through VW Identity and keeps the tokens in memory. It then reads the old MyŠkoda endpoints. Set either `api_key` or `email` and `password`, not both. The plugin follows the consent step of a normal login and skips an optional marketing consent page. A pending terms confirmation in the MyŠkoda app or website fails the login with a notice until accepted. Škoda marks the old API as out of service and can stop it at any time. The account API is unofficial and not affiliated with Škoda.

**Rate limit:** the Public API allows 20 requests per hour and vehicle, commands included. The default of one request per hour leaves almost the whole quota free. A `429` is answered by waiting for `Retry-After` or `RateLimit-Reset`, and the last data stays on screen. The account API has no documented quota. One refresh sends up to nine GET requests, so the default of one hour keeps the load low. A failing request is retried at the next interval, not in a loop.

**Demand:** Paperboy names the next moment a device needs the vehicle data and the plugin reads then, never more often than `refresh` ([ADR 0126](../adr/0126-a-schedule-event-for-plugin-demand.md)). Between those moments it idles and answers every request from the last state. A device that syncs every 30 minutes therefore still costs one read per hour, and a page that no display shows costs none.

**Key expiry:** every Public API answer carries `X-API-Key-Expires-At`. The plugin logs one line when less than seven days are left. An expired key (`401`, `api-key-expired`) fails the widgets with a notice. A key can only be created in the MyŠkoda app, because there is no refresh flow. A `403` (`api-key-not-authorized`) means the key does not cover this VIN.

**Restarts:** the plugin keeps what it needs between restarts as plugin state and a blob ([ADR 0081](../adr/0081-plugin-state-over-the-protocol.md), [what a plugin keeps](../design/05-plugins.md#what-a-plugin-keeps)). `state/plugins/myskoda/state.json` holds the last answer and the times. It also holds the key expiry, a fingerprint of the credentials and the last error. `state/plugins/myskoda/blobs/render.png` holds the vehicle image. Paperboy fills both from the plugin's answers and hands them back in the `state` request after a restart. A restart within the refresh interval therefore costs no request and shows the last state at once. A `429` with `Retry-After` stays in force across a restart. A changed VIN or credentials, or unreadable state, discards it. The secret itself is never written. Account tokens live in memory only, so a restart logs in again on the next due fetch.

**Licence:** the MyŠkoda Public API is for personal use only. Commercial use, resale or redistribution is not allowed. The account API is unofficial and not documented or supported by Škoda.

## Widgets

All widgets are for image displays; the values below give a text page the same data.

- `battery`: state of charge as a large number with a bar and target marker. It shows range, charging state and power, remaining time or time of full charge, target state of charge, and capture time. Args: `range` (default `true`).
- `charging`: charging state and power, state of charge against the target, remaining time, the current charging profile with its next charging time, capture time. Args: `profile` (default `true`).
- `profiles`: the saved charging profiles with target state of charge and their preferred charging times and timers. The current profile is marked with `*`. Args: `max` (default 2, 1 to 5).
- `location`: the formatted address, the coordinates, `PARKED` or `IN_MOTION` and the capture time. Args: `coords` (default `true`).
- `climate`: air conditioning state and target temperature, the expected time to reach it, window heating, auxiliary heating and active ventilation when they run, capture time.
- `card`: the vehicle render image dithered onto the display's gray levels (Floyd–Steinberg, like the Pokédex card) with the vehicle name and a state line (state of charge, range, charging state). Args: `name` (default `true`), `state` (default `true`). Image only.
- `car`: a compact overview for small cells. It shows the name, optional license plate, state of charge and range, charging state, lock state and odometer. A state-of-charge bar with target marker closes the cell. Args: `plate` (default `false`).

A short cell keeps the battery value, the meter and the charging state. The facts drop from the bottom, and the power leaves its line before the state loses its room. The battery label drops before the meter leaves the cell. The location keeps room for the coordinates; the address ellipsizes and the capture time drops. The remaining time and the time of full charge appear only while the car charges.

The render image comes from `info.renderUrl` and is downloaded once per URL. It is cached in memory and never committed; a missing image (`RENDER_UNAVAILABLE`) leaves the card without it instead of failing. The API key is not sent to the image host. With the account API the plugin takes `renders` or `compositeRenders` of the vehicle information.

The charging state comes from `charging.status.state` and keeps short labels, because it shares a line with the power: `Getrennt` (`CONNECT_CABLE`), `Bereit` (`READY_FOR_CHARGING`), `Lädt`, `Erhaltung` (`CONSERVING`), `Entlädt` and `Unterbrochen` (`CHARGING_INTERRUPTED`); in English `Unplugged`, `Ready`, `Charging`, `Holding`, `Discharging`, `Interrupted`. An unknown value is shown as it is. Whether the cable is connected is already part of that state, so no widget repeats it from `plugConnectionState`.

## Values

A text page reads these values ([ADR 0111](../adr/0111-text-pages-from-plugin-values.md)); a value the API did not report becomes `–`:

| Value | Type | Unit | Precision | Meaning |
|---|---|---|---|---|
| `battery-soc` | number | % | 0 | state of charge |
| `battery-range` | number | km | 0 | remaining range |
| `charge-state` | text | | | charging state |
| `charge-power` | number | kW | 1 | charge power |
| `charge-remaining` | duration | | | time to full |
| `charge-target` | number | % | 0 | target state of charge |
| `car-name` | text | | | vehicle name, or the VIN |
| `license-plate` | text | | | license plate |
| `lock-state` | text | | | door lock state |
| `odometer` | number | km | 0 | odometer |
| `location` | text | | | parking address, or `Unterwegs`/`In motion` |
| `latitude`, `longitude` | number | ° | 5 | parking position |
| `climate-state` | text | | | air conditioning state |
| `climate-temperature` | number | °C or °F | 1 | target temperature, in the unit the car reports |
| `climate-reach` | timestamp | | | when the target temperature is reached |
| `profiles` | text | | | one line per charging profile: name, target and times |
| `captured` | timestamp | | | when the car sent its newest state |

## Differences from the MyŠkoda app

The API also offers:

- further remote commands: charging limit, charge mode, charging profile updates, auxiliary heating (needs the security PIN `spin`) and active ventilation;
- fuel status for combustion and plug-in hybrid cars;
- door, window, sunroof and light detail, tire pressure is not part of the API.

Doors, windows and lights beyond the overall lock state, fuel status and those further commands are not implemented yet.
