OpenRouter has full support. DeepInfra sets limits and disables keys only in its dashboard: orkeys creates, rotates
and deletes DeepInfra keys, and tracks their budget only in metrics (see [DeepInfra](DeepInfra)). OpenAI has no per-key limit and
no disabled flag: orkeys creates, rotates and deletes OpenAI keys, and tracks their budget only in metrics (see
[OpenAI](OpenAI)). The fal.ai API cannot create keys, and fal.ai has no per-key limit and no disabled flag: a person
makes each fal.ai key, and orkeys delivers, tracks and revokes it (see [fal.ai](fal-ai)). ElevenLabs has full support
for the keys of one service account. Its limits are in credits: orkeys converts them with a price per credit, and the
limit period is the billing period of the workspace (see [ElevenLabs](ElevenLabs)). Gemini (Google AI Studio) keys
are API keys of a Google Cloud project: orkeys creates, rotates and deletes them. Google has no per-key limit, no
per-key spend, no expiry and no disabled flag. orkeys reads the last use from Cloud Monitoring (see [Gemini](Gemini)).

## Support in provider commands

Gemini has no provider command. Use `orkeys keys -p <provider>`.

| Feature | OpenRouter (`or`) | DeepInfra (`di`) | OpenAI (`oa`) | fal.ai (`fal`) | ElevenLabs (`el`) |
|---|---|---|---|---|---|
| List keys (`list`) | yes | yes. Shows tokens disabled in the dashboard | yes. Keys of users and service accounts | yes | yes. Keys of one service account. `service-accounts` lists the accounts |
| Show one key (`get`) | yes | yes | yes | yes | yes |
| Create a key (`create`) | yes | yes. No limit | yes. One service account per key | no. fal.ai refuses it with `403` | yes |
| Change the limit (`update --limit`) | yes | no. Dashboard only | no per-key limit | no per-key limit | yes (`update --credit-limit`). In credits |
| Limit period (`--limit-reset`) | `daily`, `weekly`, `monthly` | no. Dashboard only | no per-key limit | no per-key limit | `monthly` only. The billing period |
| Expiry (`--expires`) | yes | no | yes. At most 365d | yes. At most 365d | yes. 15m to 90d |
| Rename (`update --name`) | yes | no | no | no | yes |
| Change scopes (`update --scopes`) | no scopes | yes | yes | no. Preset or permissions only at create | yes |
| List possible scopes (`scopes`) | no scopes | yes. From the API schema | no | no | no |
| Disable a key (`disable`) | yes | no. Dashboard only | no | no | yes |
| Enable a key (`enable`) | yes | no. Dashboard only | no | no | yes. Not a key that ElevenLabs found in public |
| Delete a key (`delete`) | yes | yes | yes | yes. A revoke cannot be undone | yes |
| Workspaces (`--workspace`) | yes | no | one project per call (`--project`), required | the workspace of the key | one service account per call (`--service-account`), required |
| Spend shown | day, week, month, total | month | day, week, month | day, week, month. An estimate | credits used in the billing period. USD with `ELEVENLABS_USD_PER_CREDIT` |
| Last use shown | yes | no | yes | no | no |

## Support in inventory mode

| Feature | OpenRouter | DeepInfra | OpenAI | fal.ai | ElevenLabs | Gemini |
|---|---|---|---|---|---|---|
| `validate`, `state` | yes | yes | yes | yes | yes | yes |
| `plan` | yes | yes | yes | yes | yes | yes |
| `apply`: create a key | yes | yes | yes | no. A person makes the key and writes it with `orkeys put` | yes | yes |
| `apply`: set the limit | yes | no. The budget is only a metric | no. The budget is only a metric | no. The budget is only a metric | yes. In credits: `budget.limit` / `usd_per_credit`, rounded down | no. The budget is only a metric |
| `apply`: `disabled: true` | yes. Sets the disabled flag | no. `validate` rejects it | no. `validate` rejects it | no. `validate` rejects it | yes. Disables the key | no. `validate` rejects it |
| `apply`: revoke a deleted manifest | yes | yes | yes | yes | yes | yes. Google keeps the key for 30 days |
| `budget.reset` | `daily`, `weekly`, `monthly` | `monthly` only. Only a metric | `daily`, `weekly`, `monthly`. Only a metric | `daily`, `weekly`, `monthly`. Only a metric | `monthly` only. The billing period | `daily`, `weekly`, `monthly`. Only a metric |
| `scopes` field | no | yes. Used only at create | yes. Used only at create | no. A person sets the permissions at fal.ai | yes. Used only at create | no |
| `rotate` | yes. The key also has a native expiry | yes. No native expiry: orkeys revokes the old key itself | yes. The key also has a native expiry. `ttl` at most 365d | by hand: reminders, then `orkeys put`. `rotate` syncs the consumers and revokes the old key | yes. The key also has a native expiry. `ttl` at most 90d | yes. No native expiry: orkeys revokes the old key itself |
| `request`, `revoke` | yes | yes | yes | no | yes | yes |
| `import`: print manifests | yes | yes | yes | yes | yes | yes |
| `apply`: adopt an `import` key | yes | yes | yes | no. Write the key to `secret`; orkeys reads the key ID from the value | yes | yes |
| `apply`: track a key (`track_only: true`) | yes | yes | yes | yes | yes | yes |
| `hygiene`: revoke keys of people who left | yes | yes | yes | no. No requested keys | yes | yes |
| `hygiene`: find unused keys | yes | no. DeepInfra has no last use | yes | no. fal.ai has no last use | no. ElevenLabs has no last use | yes. From Cloud Monitoring |
| `exporter`: spend | yes | yes. Spend this month only | yes | yes. An estimate | yes. Billing period only, converted from credits | no. Google has no per-key spend |
| `exporter`: hard limit | yes | yes. A limit set in the dashboard | no. Budget only | no. Budget only | yes | no. Budget only |
| `exporter`: last use | yes | no | yes | no | no | yes. From Cloud Monitoring |
| Old key "still in use" check at revoke | total usage | spend this month | last use (exact), spend this month | spend this month (an estimate) | spend in the billing period | last use (from Cloud Monitoring, up to 5 minutes late) |

A provider of type `void` has no API. orkeys tracks the expiry of its keys and delivers the values that a person
enters. See [Keys without an API](Keys-Without-an-API).

`orkeys keys -p <provider>` lists, creates, limits, disables, enables and deletes keys of any provider in
`policy.yaml` with the same commands for all providers. It does what all adapters can do; the provider commands
above show the fields of one API.
