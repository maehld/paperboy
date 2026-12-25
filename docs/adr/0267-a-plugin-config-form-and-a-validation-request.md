# 0267: A plugin config form and a validation request

- Status: Accepted, implemented
- Date: 2026-12-26
- Builds on: [ADR 0184](0184-a-config-editor.md) (config editor), [ADR 0055](0055-allowed-arg-values-and-gallery-form.md) (argument values), [ADR 0075](0075-plugin-versions.md) (plugin versions), [ADR 0107](0107-plugin-builds-reach-installations.md) (shared SDK changes raise every plugin), [ADR 0183](0183-a-role-based-instance-layout-and-the-v3-migration.md) (one config file per plugin), [ADR 0197](0197-a-new-plugin-file-needs-no-program.md) (a file needs no program)
- Answers: issue #963; replaces the narrower first step of #515

## Context

ADR 0184 added the config editor. A plugin file still edits its `config`
section as one raw YAML block. Plugins already declare their config keys in
`describe.Config` (`map[string]Arg`, protocol 10). The editor can build the
fields from that declaration.

A save checked syntax and `${VAR}` references only. The plugin rejected a bad
config no earlier than its next `configure`. The reload had already stopped
the old process and accepted the new file. The old working config no longer
ran.

Static `Arg` data cannot express cross-field rules. Calendar needs a user and
password for CalDAV. Dexcom needs one account name or account id. MyŠkoda
needs one credential pair. ViCare needs a token or e-mail with password. A
schema language for those rules would duplicate the plugin's own checks.

Secrets also need a rule. The raw YAML block showed a literal password or
token. A pure `${VAR}` reference is not a secret.

## Decision

1. **The form comes from `describe.Config`.** A plugin file with a declaration
   renders one field per declared key, sorted by key. Fields show type,
   default as a placeholder, required, enum choices with `enum_labels` and the
   description. A bool is a default/true/false select. A list with `enum` is
   a check box per value. Other lists and mappings keep a YAML field.
   Unrepresentable or unknown structures stay YAML.

2. **The file stays the source of truth.** A save edits only declared keys in
   the `yaml.Node` tree. Comments, order and untouched values survive. Keys in
   the file that the declaration does not name stay visible and are never
   dropped silently. A missing declaration, an unavailable plugin or a missing
   `describe` answer keeps the generic YAML block.

3. **`Arg.secret` hides a secret.** Protocol 17 adds `secret` to `Arg`.
   Secret config keys are string keys such as passwords, tokens and API keys.
   The form shows a pure `${VAR}` reference in the placeholder and hides a
   literal value. An empty
   secret field keeps the stored value. A typed replacement never echoes on a
   failed save. The state answer carries `secret_refs` and `secret_set`, never
   the secret.

4. **Paperboy checks the declaration before the write.** Static checks cover
   unknown keys, required keys, declared types, enums and dependent choices.
   They call `plugin.CheckConfig` on the expanded candidate. They also reject
   an empty required field. They run before the plugin request, so an obvious
   error starts no process.

5. **The plugin validates its cross-field rules.** Protocol 17 adds
   `validate_config`. The request carries the candidate `config` (expanded
   like `configure`), `language`, `timezone` and `now`. An optional
   `ConfigValidator` interface implements `ValidateConfig(cfg, req)`.
   `Configure` calls the same validation function, so the rules cannot
   disagree.

6. **Validation is pure and read-only.** The request performs no network
   operation, writes no state or blob, starts no background work and changes
   nothing in the running plugin. Paperboy sends it to a fresh process with
   no `configure` and no `state` request. That process gets no state
   directory and stops after the answer. Validation therefore works while
   the stored config breaks `configure`.

7. **Errors are structured messages.** `Message.config_errors` is a list of
   `{key, message}`. `key` names a config key and binds the message to its
   field; an empty key is a form-level message. Multiple errors keep their
   order. `Message.error` stays the request failure, so the editor shows a
   banner and blocks the save. A failed save writes no file and no history
   version. The form shows the submitted fields again and links each keyed
   message to its field. Errors name keys, never secret values.

8. **Older plugins keep working.** Paperboy requires protocol 13. A plugin
   below protocol 17 does not answer `validate_config`. Paperboy keeps the
   static checks from the declaration and the current configure path. Every
   shipped plugin implements validation and raises its version because
   `sdk/plugin` changed. Protocol 17 is additive.

## Alternatives

- **A declarative constraint schema.** Rejected: it needs a language for
  conditional keys and moves or duplicates every plugin rule. The plugin
  already owns its validation.
- **A dry run of `configure`.** Rejected: configure sets runtime fields and
  starts work. A dry-run flag would add branches for network and state, and
  the plugin could still forget one. A separate, pure request is smaller.
- **Reuse the `configure` error string.** Rejected: a string has one key at
  most, no binding, and fuzzy parsing of prefixes. Structured errors bind
  directly.
- **Only static validation.** Rejected: it cannot reject the password missing
  on the account path or the broken threshold order before the write.
- **Validate after the save by the next configure.** Rejected: the reload has
  already stopped the old process. The last valid config no longer runs.
- **A raw text editor beside the form.** Rejected in ADR 0184 and stays out.
  The fallback YAML block covers files without a declaration.

## Consequences

- The operator edits a plugin config as fields and sees the key of an error
  before the save. A rejected save leaves the file and the history unchanged.
- Protocol 17 adds `validate_config`, `config_errors`, `ConfigValidator` and
  `Arg.secret`. Every plugin rebuilds and raises its version.
- Every shipped plugin has one validation function shared by `configure` and
  `validate_config`.
- A plugin without a declaration or program keeps the generic YAML block.
  The editor can still create and save that file.
- A broken stored config shows the raw YAML block. A candidate is still
  validated through a fresh process, without `configure`.
- A validation request starts a short-lived process. The plugin pays a
  process start per save, not a network call.
