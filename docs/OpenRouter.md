`orkeys openrouter` (alias `or`) uses the
[Management API](https://openrouter.ai/docs/guides/overview/auth/management-api-keys). To create a management key, go to
[openrouter.ai/settings/management-keys](https://openrouter.ai/settings/management-keys).
A management key can only manage keys. It cannot call models.

| Variable | Required | Purpose |
|---|---|---|
| `OPENROUTER_MANAGEMENT_API_KEY` | yes | Management API key |
| `OPENROUTER_API_BASE` | no | API base URL. Default: `https://openrouter.ai/api/v1` |
| `OPENROUTER_WORKSPACE_ID` | no | Workspace for list, create and lookup. Same as `--workspace` |

```sh
orkeys or list                          # all pages, active keys
orkeys or list -d -o wide               # with disabled keys, all columns
orkeys or list --json | jq '.[] | select(.limit == null) | .name'
orkeys or get ci
orkeys or create --name ci --limit 20 --limit-reset monthly --expires 90d
KEY=$(orkeys or create --name tmp --expires 12h -q)   # print only the secret
orkeys or update ci --limit none --limit-reset none --name ci-old
orkeys or disable ci-old 3f2a9c
orkeys or enable ci-old
orkeys or delete ci-old -y
```

Commands that take `<key>` accept a full hash, a unique hash prefix or an exact key name.
