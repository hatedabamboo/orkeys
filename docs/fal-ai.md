The fal.ai API cannot create keys. `POST /v1/keys` needs the permission `auth:keys:create`. No key has it, also a key
with the `FULL` preset, and the dashboard cannot grant it. So `orkeys fal create` fails with `403`, and a person makes
each key at [fal.ai/dashboard/keys](https://fal.ai/dashboard/keys). In inventory mode, orkeys does the rest (see
[fal.ai keys in inventory mode](fal-ai#falai-keys-in-inventory-mode)).

`orkeys fal` uses the [Platform API](https://fal.ai/docs/api-reference/platform-apis) to list and revoke the API keys
of one fal.ai workspace. The management key needs the permissions `auth:keys:read`, `auth:keys:write` (revoke),
`billing:usage:read` and `account:users:read` (spend). A custom key with "Keys: Read, Write" and "Billing: Usage" has
them. A key with the `FULL` preset also works.

| Variable | Required | Purpose |
|---|---|---|
| `FAL_ADMIN_KEY` | yes | Management key, as `key_id:key_secret` |
| `FAL_API_BASE` | no | API base URL. Default: `https://api.fal.ai/v1` |

```sh
orkeys fal list                         # keys with spend this month
orkeys fal list -o wide                 # with day and week spend, creation time, description
orkeys fal get ci
orkeys fal delete ci -y                 # revoke
```

Limits of the fal.ai Platform API:

- A revoke cannot be undone. fal.ai has no disabled flag, so `delete` (revoke) is the only way to stop a key.
- fal.ai has no per-key spend limit. In inventory mode, orkeys keeps `budget` only as a metric
  (`orkeys_key_budget_usd`).
- A key cannot be renamed, and its preset, permissions and expiry cannot change after create.
- The secret of a new key is `key_id:key_secret`. Clients send it as `Authorization: Key <secret>`.
- `scopes` (`--scopes`) is one preset (`API`, `AGENT`, `DEPLOY`, `READONLY`, `BILLING`, `COMPUTE`, `SERVERLESS`) or a
  list of permissions such as `models:requests:submit`. The default is `API`. orkeys refuses `FULL` and
  the `auth:keys:*` permissions except `auth:keys:read`, because a key with them can create or revoke keys.
- The expiry is at most 365 days. The fal.ai dashboard allows 1 hour to 1 year. The API docs give no limit.
- Spend comes from the usage endpoint (`/models/usage`), in 1-day UTC buckets. It is the fal.ai estimate. A week starts
  on Monday. Usage of a dashboard login is not in the spend of any key.
- orkeys finds the ID of the management key from its value (`key_id:key_secret`), so `self_id` is not necessary.
  `delete` refuses to revoke the key in `FAL_ADMIN_KEY`.

## fal.ai keys in inventory mode

fal.ai keys use the flow of [Keys without an API](Keys-Without-an-API): a person makes the key, writes it to the
secret or runs `orkeys put`, and orkeys syncs the consumers and sends the rotation reminders. The fal.ai API adds
these steps:

- The value is `key_id:key_secret`. orkeys reads the key ID from it, so the state holds the fal.ai `key_id`. `put` and
  `plan` refuse a value that is not a fal.ai key, or a key that fal.ai does not list.
- The exporter shows the spend and the budget of the key. `budget` is allowed, as a metric only.
- After a new key reaches the consumers, `rotate` revokes the old key at fal.ai after `revoke_grace`. It uses the
  usage check of [Rotation](Rotation): spend on the old key after the switch stops the revoke. There is no
  `revoke_by_hand` event.
- When the manifest is deleted, `apply` revokes the key at fal.ai.
- `import` and `scopes` are not allowed. Set the permissions and the expiry when you make the key. `issued` is
  allowed.
- `track_only: true` with `import` works as for other providers: orkeys exports the spend and does not change the key.

```yaml
name: prod-media-images
kind: production
provider: fal
env: prod
description: Image generation for the media service.
issued: 2026-11-18                            # date of the key at fal.ai; change it at each rotation
budget: {limit: 300}                          # a metric only; fal.ai does not stop the key
secret:
  path: secret/llm/prod/media/images
consumers:
  - type: eso
    cluster: prod-eu
    namespace: media
    externalsecret: media-llm
    restart: [deployment/media-api]
```
