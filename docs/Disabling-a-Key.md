Set `disabled: true` in the manifest to stop a key and keep its state and secret. `plan` shows `disable`, and `apply`
disables the key at the provider (`key_disabled` event). OpenRouter and ElevenLabs have a disabled flag. OpenAI, fal.ai
and Gemini have none, and DeepInfra disables keys only in its dashboard, so `validate` rejects `disabled: true` on their
keys; delete the manifest to revoke the key. A new or imported key with `disabled: true` is disabled right after `apply` creates or adopts it.

A disabled key does not rotate, and `rotate --now` fails for it. `plan` does not change its limit, and `hygiene` does
not report it as unused. An OpenRouter key still has its native expiry; after it expires, `plan` recreates it as a
disabled key.

Remove `disabled: true` (or set `false`) to enable the key again. This works only with `track_disabled: true` in
`policy.yaml`:

| `track_disabled` | Manifest `disabled: true`, key active | Manifest not disabled, key disabled at the provider |
|---|---|---|
| `false` (default) | `disable` | nothing; the key stays disabled |
| `true` | `disable` | `enable`, then the limit is set from `budget` (`key_enabled` event) |

With `track_disabled: true`, a key disabled by hand (`orkeys or disable`) is enabled again on the next `apply`.

The state saves the manifest value of `disabled`. The exporter uses it in `orkeys_key_disabled` to tell a planned
disable from a disable outside orkeys. A state from orkeys before v0.4.3 has no such field: the first `plan` shows
`update-state` with `disabled false -> true` for each disabled key. With `track_disabled: false`, the removal of
`disabled: true` also gives `update-state`: the key stays disabled, and `orkeys_key_disabled` shows `2`.

`track_disabled` is also the default for provider keys without a manifest. With `false`, `plan`, `orkeys import` and
the exporter ignore such keys when they are disabled. With `true`, they report them. The provider option
`ignore_disabled` replaces this default for one provider. See [Keys without a manifest](Keys-Without-a-Manifest).
