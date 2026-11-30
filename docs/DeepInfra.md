> **DeepInfra cannot be automated with API keys.** DeepInfra's own rule: "Some actions are never open to an API key,
> whatever its scopes, unrestricted included: managing API keys, changing payment details, setting spending limits and
> topping up all need a dashboard login"
> ([docs](https://docs.deepinfra.com/account/authentication#api-keys)). There is no documented API session for that
> login. So with any API key, orkeys can only **read** DeepInfra: token names, limits and spend. Creating, deleting,
> limiting or disabling tokens fails with `401`, in the `di` commands and in inventory mode.

`orkeys deepinfra` (alias `di`) shows API tokens with their monthly limit and spend.

| Variable | Required | Purpose |
|---|---|---|
| `DEEPINFRA_API_KEY` | yes | API key. Reads need the `billing:read` scope |
| `DEEPINFRA_API_BASE` | no | API base URL. Default: `https://api.deepinfra.com` |

```sh
orkeys di list                          # tokens with limit and spend this month
orkeys di get ci
```

`list` and `get` read `/payment/key-limits`. An API key cannot list tokens (`/v1/api-tokens`), so scopes and creation
times are not shown. Commands that take `<token>` accept a token ID or an exact name.

The write commands (`create`, `update`, `disable`, `delete`, `scopes`) call the token and limit endpoints. They work
only with a credential that DeepInfra allows to manage keys; no API key qualifies today.

What we found about the alternative, scoped JWTs (`POST /v1/scoped-jwt`), tested on 2026-11-06:

- A JWT expires on time and cannot call management endpoints. A model allow-list is enforced.
- `spending_limit` is a total for the JWT's life, and it works only with exactly one model.
- `api_key_name` picks the key that signs and pays. Any key that may mint JWTs can bill any key in the account.
- Only the signing key can read a JWT's spend (`GET /v1/scoped-jwt`).
- Retired model names are redirected to a new model, so a JWT for an old name is refused.

orkeys does not use JWTs. To manage DeepInfra traffic fully, route it through OpenRouter with DeepInfra as the
provider: the keys are then OpenRouter keys.
