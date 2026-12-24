Limits:

- orkeys does not change a tracked key. It does not set its limit, write it to the secrets store, sync consumers,
  rotate it, disable it or revoke it. The provider does not stop the key at `budget.limit`.
- `budget.reset` must be `monthly`. DeepInfra reports spend only for the current month.
- `validate` rejects `secret`, `consumers` and `disabled: true` on a tracked key. `import` is required.

Use `track_only: true` for a key that orkeys cannot or must not manage, for example a key that another tool rotates
or a key of another team. orkeys keeps a state entry with the key ID, team, env, service, channels and budget. The
exporter then shows the key metrics with the team labels, so the spend and budget alert rules work for it. It shows
`orkeys_key_track_only 1` for the key. Alert rules use this series to tell a tracked key from a managed key.

1. Run `orkeys import --track-only`. It prints a manifest with `track_only: true` and no `secret` for each provider
   key without state.
2. Save the manifest as `teams/<team>/<name>.yaml`, fill in the `TODO` fields and open a PR.

```yaml
name: prod-search-legacy
kind: production
provider: deepinfra
env: prod
service: legacy
description: Legacy reranker, key made in the DeepInfra dashboard.
import:
  id: 3f2a9c1b7e04d5a6...
  name: reranker            # current name at the provider
track_only: true            # orkeys exports the spend and does not change the key
budget: {limit: 300}        # alert budget per month; not set at the provider
```

To track all keys of a provider, set `track_only: true` in its options. A key of that provider with
`track_only: false` is a managed key. `orkeys request` refuses a provider with `track_only: true`.

```yaml
providers:
  deepinfra:
    management_key: secret/orkeys/providers/deepinfra
    options:
      track_only: true                       # manifests of DeepInfra keys only track them
```

When you set `track_only: true` on a provider that has managed keys, `validate` fails for their manifests: they have
`secret` and no `import`. Set `track_only: false` in each of them. orkeys does not convert a managed key to a tracked
key.

| Change | Effect at `apply` |
|---|---|
| New manifest | `track`: saves the state. Reads no secret and changes nothing at the provider (`key_tracked` event) |
| Change `budget`, `service`, `env` or the team channels | `update-state`: changes only the state |
| Change `import.id` | `track`: the state gets the new key ID. The old key stays at the provider |
| Delete the manifest | `untrack`: removes the state entry. The key stays at the provider (`key_untracked` event). Does not count against `max_deletes` |
| Remove `track_only` | Nothing. `plan` shows a warning. To manage the key, delete the manifest and apply, write the key to `secret.path`, then add the manifest with `import` and without `track_only` |
| Add `track_only: true` to a managed key | Nothing. `plan` shows a warning. Add a key with a new name instead |

`rotate` and `hygiene` skip tracked keys, and `orkeys revoke` refuses them. `orkeys state` shows `tracked` in the
`ROTATION` column. The exporter shows `orkeys_key_hard_limit_usd` from the limit that the provider reports, and no
`orkeys_key_expires_timestamp_seconds` when the provider key has no expiry.
