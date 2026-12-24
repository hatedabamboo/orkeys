Limits:

- A provider that is new in the stored `policy.yaml` gets no metrics until the exporter restarts. The exporter makes
  the provider clients at start. It logs the new provider name.
- The stored copy exists only after the first `apply` with orkeys v0.4.3 or later.
- The stored copy cannot change the state store. The exporter always uses `--state` to find it.

```sh
orkeys exporter --state vault://secret/orkeys/state       # secrets and providers from the copy of policy.yaml in the state store

orkeys exporter --policy /etc/orkeys/policy.yaml          # state, secrets and providers from the file

orkeys exporter --state s3://my-bucket/orkeys/state --secrets aws \
  --provider openrouter=orkeys/providers/openrouter      # flags override the policy
```

Without `--policy`, the exporter reads the copy of `policy.yaml` that `apply` saves in the state store (`.policy`).
It reads the copy again at each poll, so a change of the provider `options` (for example `ignore_unmanaged`) needs no
restart. It ignores fields that it does not know: CI can run a newer orkeys than the exporter. When the copy is
missing or broken, the exporter logs the error, keeps the last good policy and stops the update of
`orkeys_policy_last_load_timestamp_seconds`. Without a copy and without flags, the exporter has no providers and does
not start.

The exporter polls the providers every `--interval` (default 10m) and serves the cached values. `/metrics` serves the
metrics; `/healthz` returns 200 after the first poll. It needs read access to the state and to the management keys.
Key series have the labels `name`, `team`, `kind`, `env`, `provider`, `service`, `owner`, `notify_channel`,
`alert_channel` and `reset`, so Alertmanager can route by team and channel. orkeys has no alert thresholds: an alert
rule compares `orkeys_key_spend_usd` with `orkeys_key_budget_usd`, for example `spend / budget > 0.8`. For OpenAI and
fal.ai keys this rule is the only control of spend: these providers do not stop a key at its budget.

| Metric | Meaning |
|---|---|
| `orkeys_key_spend_usd` | Spend in the current limit period (`reset`: today, this week or this month) |
| `orkeys_key_budget_usd` | `budget.limit` from the manifest for the same period. Not for `void` keys |
| `orkeys_key_hard_limit_usd` | Limit that the provider reports for the same period. A limit changed outside orkeys shows here, and differs from `orkeys_key_budget_usd`. No series for a key without a limit at the provider, and for providers without a per-key limit (OpenAI, fal.ai, Gemini). DeepInfra shows a limit set in the dashboard. A key missing at the provider shows `budget.limit` |
| `orkeys_key_usage_usd_total` | Counter of the key usage in USD, as the provider reports it. Use `increase()` or `rate()`. It resets at each rotation; DeepInfra, OpenAI and fal.ai also reset it at the start of each month, ElevenLabs at the start of each billing period. OpenAI data is hours late |
| `orkeys_key_expires_timestamp_seconds` | Expiry. Not for a tracked key without a provider expiry |
| `orkeys_key_last_used_timestamp_seconds` | Last use (OpenRouter, OpenAI and Gemini). Gemini: from Cloud Monitoring, up to 5 minutes late. OpenRouter reports the request time for recently used keys, so treat it as "recently used", not as an exact time |
| `orkeys_key_created_timestamp_seconds` | Creation time of the key at the provider. When the provider does not report it: the time when orkeys created or adopted the key |
| `orkeys_key_rotation_state` | 0 idle, 1 consumers not synced, 2 old key waits for revoke, 4 failed |
| `orkeys_key_pending_revoke_timestamp_seconds` | Earliest planned revoke time of an old key after a rotation. `rotate` holds the revoke while the old key is in use. A value far in the past means that a consumer still uses the old key |
| `orkeys_key_missing` | 1 if the key is not found at the provider, or a `void` key has no value yet. A `void` key with a value shows 0: orkeys cannot see it at the vendor |
| `orkeys_key_disabled` | 0 enabled, 1 disabled by the manifest (`disabled: true`), 2 disabled at the provider and not in the manifest. DeepInfra: a key disabled in the dashboard, or with a limit of 0. No series for a missing key |
| `orkeys_key_track_only` | 1 if the key has `track_only: true`: orkeys does not rotate it, and a person must renew it before `orkeys_key_expires_timestamp_seconds`. 0 for a managed key |
| `orkeys_unmanaged_keys{provider}` | Provider keys without state that the provider options do not ignore. Not exported with `report_unmanaged: false`. The exporter reads the options from `--policy` or from the copy in the state store |
| `orkeys_provider_poll_success{provider}` | 1 if the last poll worked |
| `orkeys_provider_last_poll_timestamp_seconds{provider}` | Last successful poll |
| `orkeys_state_last_load_timestamp_seconds` | Last successful state load |
| `orkeys_policy_last_load_timestamp_seconds` | Last successful load of `policy.yaml` from the state store. Not exported with `--policy`. Alert when it is older than 30m |
| `orkeys_exporter_build_info{version}` | Always 1. `version` is the orkeys version of the exporter. CI and the exporter must read the same state and policy format, so compare it with the version in CI |
| `orkeys_last_success_timestamp_seconds{operation}` | Last successful `apply`, `rotate`, `hygiene`, `request`, `revoke`. Alert when `rotate` is older than 2h: without it, keys with a native expiry expire at the provider |

The exporter runs all the time with the management keys. Give it its own management keys where the provider allows
it, and keep them in a secret that only the exporter reads.

## Containers

The `Dockerfile` builds a distroless image with only the `orkeys` binary. It is enough for the exporter and for every
command except `rotate` with consumers, which runs `kubectl`. For `rotate`, run orkeys where `kubectl` and the cluster
contexts are available, for example in CI.
