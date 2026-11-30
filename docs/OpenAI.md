`orkeys openai` (alias `oa`) uses the [Admin API](https://platform.openai.com/docs/api-reference/administration) to
manage the API keys of one project. Create an Admin API key at
[platform.openai.com/settings/organization/admin-keys](https://platform.openai.com/settings/organization/admin-keys).
An Admin API key cannot call models.

| Variable | Required | Purpose |
|---|---|---|
| `OPENAI_ADMIN_KEY` | yes | Admin API key |
| `OPENAI_PROJECT_ID` | yes | Project ID (`proj_...`). Same as `--project` |
| `OPENAI_API_BASE` | no | API base URL. Default: `https://api.openai.com/v1` |

```sh
orkeys oa list                          # keys with spend this month
orkeys oa list -o wide                  # with owner, day and week spend
orkeys oa get ci
orkeys oa create --name ci --expires 90d
orkeys oa create --name reader --scopes api.all.read
KEY=$(orkeys oa create --name tmp --expires 12h -q)   # print only the secret
orkeys oa update ci --expires 30d       # new expiry, counted from now
orkeys oa delete ci -y
```

Limits of the OpenAI Admin API:

- OpenAI has no per-key spend limit. In inventory mode, orkeys keeps `budget` only as a metric
  (`orkeys_key_budget_usd`). Limits per project and per organization are set in the OpenAI dashboard.
- OpenAI has no disabled flag. `delete` is the only way to revoke a key.
- The Admin API cannot create a key for a user. `create` makes a service account with the key name, and then one key
  for it. `delete` deletes the key, and also the service account when the account has no other keys.
- A key cannot be renamed. The expiry is at most 365 days, and `update --expires` counts it from the time of the call.
- Spend comes from the costs endpoint (`/organization/costs`), in 1-day UTC buckets. OpenAI fills them with a delay,
  so the spend of today is not complete. A week starts on Monday.

Commands that take `<key>` accept a key ID or an exact key name.
