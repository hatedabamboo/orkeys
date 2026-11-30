Limits first:

- Service accounts are only for multi-seat workspaces, and only a workspace admin can manage them.
- The API lists only the keys of service accounts. orkeys cannot see, import or revoke the keys that members make in
  the dashboard (personal and workspace keys). Move their consumers to service account keys, then delete the old keys
  in the dashboard.
- A new service account has no access to the resources of the workspace (voices, projects, agents). Add it to a
  group, or share the resources with it. Its keys can then use them.
- To create, change and delete keys, orkeys needs two permissions. Without them, a key can only list the service
  accounts and their keys.
  - The management key needs the permission `service_account_write`. Without it, ElevenLabs answers `401` with
    `missing_permissions`.
  - The owner of the management key needs the group permission `service_accounts_manage`. For a key of a service
    account, add that service account to a workspace group with this permission. Without it, ElevenLabs answers `403`
    with `missing_group_permissions`.

orkeys manages the API keys of one service account through the
[service account API](https://elevenlabs.io/docs/api-reference/service-accounts/api-keys/create). The keys of a
service account call the models like personal keys. Their permissions set what they can do.

`orkeys elevenlabs` (alias `el`) manages the keys of one service account directly. It shows limits and usage in
credits. With `ELEVENLABS_USD_PER_CREDIT`, it also shows them in USD.

| Variable | Required | Purpose |
|---|---|---|
| `ELEVENLABS_ADMIN_KEY` | yes | Management key |
| `ELEVENLABS_SERVICE_ACCOUNT` | yes, except for `service-accounts` | `service_account_user_id`. Same as `--service-account` (`-s`) |
| `ELEVENLABS_API_BASE` | no | API base URL. Default: `https://api.elevenlabs.io` |
| `ELEVENLABS_USD_PER_CREDIT` | no | Price of one credit. Adds spend and limit in USD to the output |

```sh
orkeys el service-accounts              # find the service_account_user_id
orkeys el list                          # keys with credits used and the credit limit
orkeys el list -o wide                  # with hint, creation time and permissions
orkeys el get ci                        # also the disable reason and allowed IPs
orkeys el create --name ci --expires 30d --credit-limit 100000
orkeys el create --name stt --scopes speech_to_text
KEY=$(orkeys el create --name tmp --expires 1h -q)   # print only the secret
orkeys el update ci --credit-limit none --expires 60d
orkeys el update ci --name ci-old --scopes text_to_speech
orkeys el disable ci
orkeys el enable ci
orkeys el delete ci -y
```

Commands that take `<key>` accept a key ID or an exact key name. In inventory mode, the same keys are available
with `orkeys keys -p <provider>`.

Set up:

1. Create a service account (ElevenLabs dashboard, or `POST /v1/service-accounts`). Give it access to the resources
   that the keys need. Copy its `service_account_user_id`.
2. Make a management key with the permission `service_account_write`. Its owner needs the group permission
   `service_accounts_manage`. Write the key to the `management_key` secret, or set `ORKEYS_<NAME>_KEY`.
3. Add the provider to `policy.yaml`:

```yaml
providers:
  - name: elevenlabs
    kind: elevenlabs
    management_key: secret/orkeys/providers/elevenlabs
    options:
      service_account: sa_abc123                         # the service account that holds the keys
      usd_per_credit: "0.00018"                          # price of one credit in your plan
```

| Option | Required | Purpose |
|---|---|---|
| `service_account` | yes | `service_account_user_id` of the service account. `workspace` also works |
| `usd_per_credit` | yes | Price of one credit in USD. orkeys uses it to convert `budget.limit` to credits, and the credits used to spend. Example: 500,000 credits for $99 is `0.000198` |

Limits of the ElevenLabs API:

- The key limit (`character_limit`) is in credits. orkeys sets `budget.limit / usd_per_credit` credits, rounded
  down. The spend that orkeys shows is credits used × `usd_per_credit`. It is correct only when the price matches
  your plan. Credits of a usage-based overage can cost more.
- The API docs also call the limit "characters". It counts credits: the same text costs a different number of credits
  with each model.
- The credits used (`character_count`) change about one minute after a request. A request over the limit fails with
  `401` and `quota_exceeded`. A client can take this for a bad key.
- The limit and the spend reset at the start of the billing period of the workspace, not on the 1st of the month. So
  `budget.reset` is `monthly` only. Spend per day and per week is not available.
- ElevenLabs has no last use, so `hygiene` cannot find unused keys.
- The expiry is 15 minutes to 90 days from now. A workspace can refuse keys that never expire. Then set `ttl` on
  every key.
- In inventory mode, orkeys does not rename a key or change its permissions after create. `orkeys el update` can.
- `scopes` is a list of permissions, for example `[text_to_speech, voices_read]`. The default is
  `[text_to_speech, speech_to_speech, speech_to_text, voices_read, models_read]`. orkeys refuses `all`,
  `service_account_write`, `create_user_api_key`, `group_members_manage`, `workspace_members_invite`,
  `workspace_members_remove` and `workspace_write`, because a key with them can make keys or add members.
- orkeys finds the management key in the list from the hash of its value (`hashed_xi_api_key` is its SHA-256), so
  `self_id` is not necessary. The management key does not show as unmanaged, and `orkeys el disable` and `delete`
  refuse it.
- ElevenLabs disables a key that it finds in public (`disable_reason: exposed_publicly`). orkeys refuses to enable
  such a key, also with `track_disabled: true`: `apply` and `orkeys el enable` fail for it. Rotate the key (`orkeys rotate --now <name>`).

Run `orkeys <provider> <command> --help` to see all flags.
