`orkeys deepinfra` (alias `di`) lists, creates and deletes DeepInfra API tokens, and changes their scopes.

Limits of the DeepInfra API:

- DeepInfra sets spending limits only with a dashboard login. `POST /payment/key-limits` refuses every API key with
  `403`. orkeys creates tokens without a limit. In inventory mode, `budget` is a metric only
  (`orkeys_key_budget_usd`). Set a limit in the dashboard to stop a key at a spend.
- DeepInfra disables and enables tokens only in the dashboard. `validate` rejects `disabled: true` on DeepInfra keys.
  Delete the manifest to revoke the key. `orkeys di list` shows a token that the account or DeepInfra disabled.
- A token has no expiry. orkeys revokes the old key itself at rotation.
- DeepInfra allows two tokens with the same name. Commands that take `<token>` refuse a name that matches more than
  one token: use the token ID.
- The management key needs the `account_api_key` scope. It is a sensitive scope: the account owner enables it in the
  dashboard (Account, Danger zone, "Allow API keys to manage API keys"). No API key can grant it to another key.

| Variable | Required | Purpose |
|---|---|---|
| `DEEPINFRA_API_KEY` | yes | API key. `list` and `get` need `billing:read` and `account_api_key:read`. `create`, `update` and `delete` need `account_api_key` |
| `DEEPINFRA_API_BASE` | no | API base URL. Default: `https://api.deepinfra.com` |

```sh
orkeys di list                          # tokens with limit and spend this month
orkeys di list -o wide                  # with scopes and display prefix
orkeys di get ci                        # also shows who disabled the token and why
orkeys di create --name ci              # scope inference
orkeys di create --name reader --scopes inference,models:read
KEY=$(orkeys di create --name tmp -q)   # print only the secret
orkeys di update ci --scopes inference  # replace the scopes
orkeys di delete ci -y
orkeys di scopes                        # scopes a token can have
```

`list` and `get` read `/v1/api-tokens` and `/payment/key-limits`. A key without `account_api_key:read` cannot list
tokens: orkeys then shows key limits only, without scopes, creation times and the disabled flag. `STATUS` is
`disabled` for a token disabled in the dashboard, and `blocked` for a token with a limit of 0.

`create` and `update` refuse `unrestricted` and `account_api_key`. An `unrestricted` key has every non-sensitive
scope, also scopes that DeepInfra adds later. DeepInfra does not list scopes to API keys: `orkeys di scopes` then
shows the scopes of the API schema.

| Scope | Allows |
|---|---|
| `inference` | Model calls. The orkeys default |
| `models:read`, `models` | Read models; deploy and change models |
| `account:read` | Profile, rate limits, GPU pool |
| `billing:read` | Usage, invoices, key limits and spend |
| `account_api_key:read` | List tokens and read one token. Never a secret |
| `account_api_key` | Create, change and delete tokens. Sensitive |
| `lora`, `voice`, `batch`, `metrics`, `account_scoped_jwt`, `compute:sandbox`, `compute:agents` | Other APIs. A scope `x` also grants `x:read` |

In inventory mode, a `deepinfra` provider creates, rotates, requests and revokes keys. `plan` shows no `update-limit`
for DeepInfra keys. With `track_disabled: true`, `plan` warns about a key disabled in the dashboard: enable it in
the dashboard, or rotate the key. The exporter shows a limit from the dashboard as `orkeys_key_hard_limit_usd`.

Scoped JWTs (`POST /v1/scoped-jwt`), tested on 2026-11-06. orkeys does not use them:

- A JWT expires on time and cannot call management endpoints. A model allow-list is enforced.
- `spending_limit` is a total for the JWT's life, and it works only with exactly one model.
- `api_key_name` picks the key that signs and pays. Any key that may mint JWTs can bill any key in the account.
- Only the signing key can read a JWT's spend (`GET /v1/scoped-jwt`).
- Retired model names are redirected to a new model, so a JWT for an old name is refused.
