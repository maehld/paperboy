# 0284: Choose an ENV or a password for a config secret

- Status: Accepted, implemented
- Date: 2026-12-30
- Amends: [ADR 0184](0184-a-config-editor.md) (secret fields), [ADR 0267](0267-a-plugin-config-form-and-a-validation-request.md) (`Arg.secret` form)
- Answers: issue #1009

## Context

A secret config field was a password input. It hid a pure `${VAR}` reference too, although ADR 0267 treats a pure reference as safe. An empty secret field kept the stored value, so the operator could not remove a stored password or token. Switching MyŠkoda from email and password to an API key failed until the operator edited the file by hand.

## Decision

1. **A secret field has a source.** The operator selects `ENV` or `Password` for every secret field in the manifest and plugin forms. The manifest covers `download.token` and `ui.password`; the plugin form covers every string key with `Arg.secret`. The controls use one `secret.<key>.*` name set.
2. **ENV selects a variable name.** A select lists the environment variables of Paperboy with a non-empty value. It also lists a stored reference that is not set. The select never shows a value. The option `unset` removes the key. A selection writes the raw `${VAR}` reference.
3. **Password enters a literal secret.** The input stays masked and never echoes a stored literal. A stored literal shows a Clear control. Clear removes the key on save. An empty password field without Clear keeps the stored literal.
4. **The controls work without JavaScript.** The page renders both controls, and the server reads the selected source. JavaScript only toggles their visibility and disables the value input when Clear is checked. A failed save shows the selected source, the chosen variable and a pending clear again.
5. **The API writes the same state.** A form carries `clear` with the keys to remove. A plugin key is the config key; a manifest path is `ui.password` or `download.token`. A non-empty value still replaces the stored secret.
6. **A pure reference stays visible.** ADR 0267 still hides a literal value. The selected environment variable shows its name, not its value.

## Alternatives

- **A show/hide toggle on the password input.** Rejected: the operator still types `${VAR}` by hand and can make a typo.
- **An empty password field clears the value.** Rejected: browser autofill or an untouched save would remove a working secret. A separate Clear control is explicit.
- **A list of all environment variables of the host.** Rejected: a secret needs the value in the Paperboy process to expand. An unset variable fails the save.

## Consequences

- The operator can switch a plugin from an environment reference to a literal password, and from a literal secret to an unset key, without editing YAML.
- The operator can clear `ui.password` and `download.token`. Clearing `ui.password` removes the UI authentication when saved.
- The ENV list shows the names of Paperboy's environment variables to an authenticated operator. Values stay out of the page.
- The form adds one shared template and one script. The JSON API gains an optional `clear` map.
