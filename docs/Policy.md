| Field | Default | Meaning |
|---|---|---|
| `state` | `vault://secret/orkeys/state` | State store: `vault://<mount>/<path>` or `s3://<bucket>/<prefix>` |
| `secrets` | `vault` | Secrets store: `vault` or `aws` (Secrets Manager) |
| `providers[]` | | Provider accounts. A list of `{name, kind, ...}`, or a map from name to config. See [Providers](Policy#providers) |
| `providers[].name` | | Name used in manifests (`provider:`), kinds, state and metrics. Matches `^[a-z][a-z0-9-]*$` |
| `providers[].kind` | the name | Provider type: `openrouter`, `deepinfra`, `openai`, `fal`, `elevenlabs`, `gemini` or `void` (no API, see [Keys without an API](Keys-Without-an-API)) |
| `providers[].management_key` | | Secret path with field `key` (and optional `self_id`, `workspace`, `base_url`, and the provider options). Optional if `ORKEYS_<NAME>_KEY` is set |
| `providers[].workspace`, `base_url` | | OpenRouter workspace, OpenAI project ID, ElevenLabs service account or Google Cloud project of Gemini; API base URL |
| `providers[].options` | | Settings of the provider. All types: `report_unmanaged`, `ignore_disabled`, `ignore_unmanaged` (see [Keys without a manifest](Keys-Without-a-Manifest)) and `track_only` (see [Tracking a key](Tracking-a-Key)). `openai`: `project` (the project ID, required here or in `workspace`). `elevenlabs`: `service_account` (required here or in `workspace`) and `usd_per_credit` (required), see [ElevenLabs](ElevenLabs). `gemini`: `project` (the Google Cloud project, required here or in `workspace`) and `service_account` (binds new keys to it), see [Gemini](Gemini). `void`: `console` (the vendor page for keys; events show it). Unknown options are errors |
| `envs` | `[prod, staging, dev]` | Allowed `env` values of manifests |
| `name_prefix` | `{env}-{team}-` | Required start of key names. `{env}` and `{team}` are replaced. `""` turns the check off |
| `naming` | `^[a-z0-9][a-z0-9._-]*$` | Regex that every key name must match |
| `kinds.<name>` | | Key kinds. At least one is required. See below |
| `clusters.<name>.context` | cluster name | kubectl context for a cluster used in `consumers` |
| `github.org` | | Org for owner checks in `hygiene` and for team members from GitHub teams |
| `github.api_url`, `github.keys_url` | `https://api.github.com`, `https://github.com` | For GitHub Enterprise |
| `track_disabled` | `false` | `true`: `plan` also enables manifest keys that are disabled at the provider but not in the manifest. See [Disabling a key](Disabling-a-Key) |
| `max_deletes` | `3` | Most keys that one `apply` revokes because their manifests are gone, or forgets because their provider is gone. `apply --allow-deletes <n>` raises it for one run. See [Apply safety](Inventory-Mode#apply-safety) |

## Providers

Each entry is one provider account. `kind` sets the provider type, and `name` is how manifests refer to it. Two
entries can have the same kind, for example two OpenRouter accounts or two workspaces of one account:

```yaml
providers:
  - name: openrouter-private
    kind: openrouter
    management_key: secret/orkeys/providers/openrouter-private
  - name: openrouter-public
    kind: openrouter
    management_key: secret/orkeys/providers/openrouter-public
  - name: deepinfra                                    # kind defaults to the name
    management_key: secret/orkeys/providers/deepinfra
  - name: openai
    management_key: secret/orkeys/providers/openai     # an Admin API key
    options:
      project: proj_abc123                             # the project that holds the keys
  - name: fal
    management_key: secret/orkeys/providers/fal        # lists, reads spend and revokes; cannot create
  - name: elevenlabs
    management_key: secret/orkeys/providers/elevenlabs
    options:
      service_account: sa_abc123                       # the service account that holds the keys
      usd_per_credit: "0.00018"                        # converts budgets and spend to and from credits
  - name: gemini
    management_key: secret/orkeys/providers/gemini     # a service account key file; omit for ADC
    options:
      project: acme-gemini                             # the Google Cloud project that holds the keys
```

The map form still works. The map key is the name, and the kind defaults to it:

```yaml
providers:
  openrouter:
    management_key: secret/orkeys/providers/openrouter
  openrouter-public:
    kind: openrouter
    management_key: secret/orkeys/providers/openrouter-public
```

The env var override uses the name in upper case, with `-` as `_`: `openrouter-private` reads
`ORKEYS_OPENROUTER_PRIVATE_KEY` and `ORKEYS_OPENROUTER_PRIVATE_SELF_ID`.

Do not point two entries at the same keys: two management keys of one OpenRouter account without different
`workspace` values. Then each entry lists the keys of the other as unmanaged.

The state stores the provider name of each key. Do not rename a provider that has keys: `plan` then shows
"provider or kind changed". To move keys to a new name, add manifests with new key names.

### Remove a provider

Without the provider, orkeys has no management key and cannot revoke its keys. Revoke them first:

1. Delete the manifests of the provider keys and run `apply`. `apply` revokes the keys at the provider.
2. Remove the provider from `providers` and from the `providers` of each kind. Run `apply` again.

When the provider is already gone, `plan` shows `forget` for each of its keys in the state. `forget` deletes the
secret fields, the GitHub secrets and the state. The key stays live at the provider: `apply` sends `revoke_by_hand`
with the key ID, and a person revokes the key. A tracked key gets `untrack`. `forget` counts against `max_deletes`.
`rotate` skips these keys until `apply` removes them.

## Kinds

You name the kinds and set their values. A kind name matches `^[a-z][a-z0-9-]*$`. The `source` of a kind sets how
its keys are made and how they end:

- `manifest`: keys come from manifests in `teams/`. orkeys writes them to the secrets store and rotates them before
  they expire.
- `request`: keys come from `orkeys request`. orkeys encrypts them to the owner. They expire at `ttl` and are not
  renewed. Requested key names are `<kind>-<login>-<time>`, so no manifest name can start with `<kind>-`.

A manifest can also use a kind with `source: request`. Limits: the key has no owner, does not count against
`max_active` or `max_total_limit`, and is not renewed. `apply` creates it and writes it to `secret`. `rotate` emits
`expiry_notice` `notify_before` the expiry. At the expiry, `rotate` revokes the key and deletes its secret fields. The
state stays with `expired: true`, so `apply` does not create the key again; `plan` shows a warning. Delete the
manifest: the next `apply` removes the state. For a new key, add a manifest with a new name.

| Field | Source | Default | Meaning |
|---|---|---|---|
| `source` | all | `manifest` | `manifest` or `request` |
| `ttl` | all | required | Manifest keys: the default and the longest allowed `ttl`. Requested keys: the default and the longest `--ttl` |
| `providers` | all | all in `providers` | Providers allowed for this kind |
| `budget.reset` | all | `monthly` | Default limit period: `daily`, `weekly` or `monthly`. Requested keys always use it |
| `budget.limit` | all | `max_limit` | Default limit in USD when the manifest or the request gives none |
| `max_limit` | all | none (required for `request`) | Highest allowed limit |
| `rotate_before` | `manifest` | `3d` | Start rotation this long before expiry. Must be shorter than `ttl` |
| `revoke_grace` | `manifest` | `24h` | Keep the old key this long after consumers switched |
| `recheck_grace` | `manifest` | `24h` | After the first use of the old key after the switch, wait this long and check again. No new use: orkeys revokes the old key |
| `notify_before` | `request` | none | Send `expiry_notice` this long before expiry |
| `max_active` | `request` | none | Active keys of this kind per person |
| `max_total_limit` | `request` | none | Sum of limits of this kind per person |

```yaml
kinds:
  production:
    ttl: 90d
    budget: {reset: monthly, limit: 100}
  batch:                          # short-lived job keys, rotated monthly
    ttl: 30d
    rotate_before: 1d
    budget: {reset: daily}
    max_limit: 50
    providers: [openrouter]
  personal:
    source: request
    ttl: 14d
    budget: {limit: 25}
    max_limit: 100
    max_active: 3
    notify_before: 3d
    providers: [openrouter]
```

If you remove a kind from the policy while keys of it exist, `plan` and `rotate` keep the requested keys of that kind
and revoke them at expiry. `rotate` fails for manifest keys of that kind until the kind is back or the manifests use
another kind.
