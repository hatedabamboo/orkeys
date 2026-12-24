| Field | Required | Meaning |
|---|---|---|
| `name` | yes | Same as the file name. Must match `naming` and start with `name_prefix` |
| `kind` | yes | A kind from `kinds`. A key of a kind with `source: request` is not rotated: `rotate` revokes it at expiry. See [Policy](Policy#kinds) |
| `provider` | yes | A provider name from `providers`, allowed by the kind |
| `env` | yes | One of `envs` |
| `service` | no | Free text; exported as a metric label |
| `description` | yes | |
| `scopes` | no | DeepInfra, OpenAI, fal.ai and ElevenLabs. DeepInfra default: `[inference]`; `unrestricted` and `account_api_key` are not allowed. OpenAI default: all permissions of the service account; for example `[api.all.read]`. fal.ai: one preset or a list of permissions, default `[API]`; `FULL` and `auth:keys:*` other than `auth:keys:read` are not allowed. ElevenLabs: a list of permissions, default `[text_to_speech, speech_to_speech, speech_to_text, voices_read, models_read]`; `all` and the permissions that manage keys, members or the workspace are not allowed |
| `budget.limit` | no | Limit in USD at the provider; the provider blocks the key when spend in the period reaches it. OpenAI, fal.ai and Gemini have no per-key limit: orkeys only exports the budget as a metric. ElevenLabs: converted to credits with `usd_per_credit`. Default: the kind `budget.limit`. Up to the kind `max_limit`. Not allowed for `void` providers |
| `budget.reset` | no | Limit period: `daily`, `weekly`, `monthly` (DeepInfra: monthly only). Default: the kind `budget.reset` |
| `ttl` | no | `90d`, `2w`, `24h`. Default and maximum: the kind `ttl`. OpenAI and fal.ai: at most `365d`. ElevenLabs: at most `90d` |
| `secret.path`, `secret.field` | path: yes, except with `track_only: true` or a `void` provider | Where the key goes. Vault: `<mount>/<path>`; AWS: secret name. Field default `api_key`. Other fields in the same secret are kept. `secret` is one mapping or a list of mappings: orkeys writes the same key to each place. Two keys can share a path, not a path and field. A delete or a move of a key keeps a field that another manifest lists. `plan` does not delete a `fal` or `void` key while such a field holds its value |
| `consumers[]` | no | `type` (`eso`, `direct` or `github`). For `eso` and `direct`: `cluster`, `namespace`, `externalsecret` (eso), `restart` (`deployment/x`, `statefulset/x`, `daemonset/x`, `cronjob/x`). orkeys restarts only what `restart` lists. For `github`: `repo` (`owner/repo`) or `org`, `environment` (repo only), `name`, `visibility` (org only: `private` (default) or `all`), `workflows` (repo only: a list of `{workflow, ref, inputs}` to run after each write). See [GitHub Actions secrets](GitHub-Actions-Secrets). A field of another type is an error |
| `import.id`, `import.name` | no | Adopt an existing provider key instead of creating one. `name` is its current name at the provider. See below |
| `disabled` | no | `true` disables the key at the provider and stops its rotation. Default `false`. Not for OpenAI and fal.ai keys. See below |
| `issued` | no | `void` keys only. Date of the value in `secret` (`YYYY-MM-DD`). The key expires at `issued` plus `ttl`. A change tells `apply` that the secret holds a new value. See [Keys without an API](Keys-Without-an-API) |
| `track_only` | no | `true`: orkeys saves the state of the `import` key and exports its metrics, and does not change the key. Default: the provider option `track_only`. `false` on a key of a provider with `track_only: true` makes a managed key. See [Tracking a key](Tracking-a-Key) |

```yaml
secret:                             # one key in two places; each rotation updates both
  - path: kv/llm/prod/search/env
    field: api_key
  - path: kv/llm/staging/search/env
    field: OR_API_KEY
consumers:
  - type: eso                       # force-sync, then restart the API
    cluster: prod-eu
    namespace: search
    externalsecret: search-llm
    restart: [deployment/search-api]
  - type: eso                       # force-sync only; the worker reloads the mounted secret
    cluster: prod-eu
    namespace: search
    externalsecret: search-worker-llm
```
