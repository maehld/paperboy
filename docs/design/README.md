[← Paperboy](../../README.md)

# Design documents

These documents describe how Paperboy works **today**. They keep the structure of the system and the reason behind it. They do not repeat the tasks: [`../setup.md`](../setup.md), [`../content.md`](../content.md), [`../runtime.md`](../runtime.md) and [`../releases.md`](../releases.md) describe what you do, and [`../plugins/`](../plugins/README.md) documents every plugin.

Each document ends with a list of the decisions it carries. The [ADRs](../adr/README.md) keep the history: what was decided, what it replaced and why. An ADR is not the place to read the current state. A design document is not the place to read why an old approach was dropped.

| Document | Content |
|---|---|
| [`01-system.md`](01-system.md) | Goals, parts and processes, instance directory and format, configuration, reload, data flow |
| [`02-content.md`](02-content.md) | Pages, widgets, the split layout, typography, text pages, plans, triggers, conditions |
| [`03-devices.md`](03-devices.md) | Display types, device files, device API, device state, power model, page delivery, firmware, hardware findings |
| [`04-operator-ui.md`](04-operator-ui.md) | Overview, plan preview, virtual display, editors, text scale calculator, page and plan API, password |
| [`05-plugins.md`](05-plugins.md) | Plugin protocol, plugin host, versions, state and blobs, value conditions, the shipped plugins |
| [`06-delivery.md`](06-delivery.md) | Release trains, assets, workflows, the download client, channels, cache, inventory |
| [`07-design-language.md`](07-design-language.md) | The shared type scale, the layout line tokens and the components of plugin widgets |
| [`08-operator-ui.md`](08-operator-ui.md) | The operator UI style: roles, type, space, components, a new page ([ADR 0189](../adr/0189-the-ui-style-lives-in-the-design-documents.md)) |

[`../glossary.md`](../glossary.md) fixes the terms that all documents use.
