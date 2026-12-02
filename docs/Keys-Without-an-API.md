Limits:

- orkeys cannot make, rotate or revoke the key at the vendor. A person does it. orkeys tells the team when.
- orkeys has no spend data. `budget`, `import` and `track_only` are not allowed.
- The key ID is a hash of the key name and the value (`fp-...`). The hash goes to the state and to the secret
  metadata. It is safe for random API keys. It does not protect a short password.
- `plan` reads the secret values of `void` and fal.ai keys. The `plan` job needs read access to them.
- orkeys does not see a new value in the secret by itself. Change `issued` in the manifest, or run `orkeys put`.
- `put` needs write access to the state store and the secrets store. For a fal.ai key, it also needs the fal.ai
  management key.
- The consumers sync in the next `rotate` run, with the credentials of that run.

fal.ai keys use this flow too, because the fal.ai API cannot create keys. orkeys revokes their old keys and shows
their spend. See [fal.ai keys in inventory mode](fal-ai#falai-keys-in-inventory-mode).

Use a provider of type `void` for a vendor without a key API. orkeys tracks the expiry of the key, writes the value
to `secret`, syncs the consumers and sends reminders. A key without `secret` is only an expiry date: orkeys sends the
reminders and exports the expiry. `consumers` need a `secret`.

The key expires at `issued` plus `ttl`. Without `issued`, it expires at `ttl` after the time when orkeys got the
value.

```yaml
providers:
  - name: elevenlabs
    kind: void                                         # no API and no management key
    options:
      console: https://elevenlabs.io/app/settings/api-keys   # link in the reminders
```

```yaml
name: prod-voice-tts
kind: production
provider: elevenlabs
env: prod
description: TTS for the voice gateway.
issued: 2026-09-01                            # date of the value in secret; change it at each rotation
ttl: 90d                                      # rotation period; default: the kind ttl
secret:
  path: secret/llm/prod/voice/tts
consumers:
  - type: eso                                 # force-sync, then restart, after each new value
    cluster: prod-eu
    namespace: voice
    externalsecret: voice-llm
    restart: [deployment/voice-gw]
```

1. Merge the manifest. `apply` registers the key (`register`). `plan` shows the case:
   - The secret holds a value: orkeys adopts it.
   - The secret is empty: the key waits for a value. `plan` warns, and `rotate` sends a `value_missing` alert once a
     day. Write the key to the secret: the next `plan` shows `adopt-value`. Or run `orkeys put`.
   - The places in `secret` hold different values: `plan` warns and registers nothing. Make the values equal.
2. At `rotate_before`, `rotate` sends `expiry_notice`. After the expiry, it sends `key_expired` once a day.
3. Make a new key at the vendor. Then do one of these:
   - Write the key to the secret and change `issued` in the manifest. `plan` shows `adopt-value` with the new hash.
     The PR records the rotation.
   - Run `orkeys put <key>` and paste the key, or pipe it to stdin. `put` writes it to all places in `secret`.
     If the manifest has `issued`, the event tells you the new date to write there.
4. The next `rotate` syncs the consumers and sends `revoke_by_hand` with the hash of the old key. Revoke the old
   key at the vendor. After `revoke_grace`, orkeys forgets the old hash.

```sh
orkeys put prod-voice-tts                         # issued now
pbpaste | orkeys put prod-voice-tts --issued 2026-09-01
```

For a key without `secret`, `put` reads no value and sets only the dates.

When `issued` changes, `plan` reads the secret:

| Secret holds | `plan` shows |
|---|---|
| A new value | `adopt-value`: new hash, new dates. The old hash waits for `revoke_by_hand` |
| The same value | `set-dates`: only the dates change. Check that you wrote the new key: "same value" in the plan means that you did not |
| Different values in the places | A warning. No action |
| Nothing | A warning. No action |

| Change | Effect at `apply` or `rotate` |
|---|---|
| New manifest | `register`: saves the state. Adopts the value in `secret` if it is set. `plan` refuses a value whose key ID is in the state of another key: write a new key to `secret`, then run `apply`. `orkeys put` needs a state |
| Change `issued` | `adopt-value` or `set-dates`, see above |
| Change `ttl` | `set-dates`: the expiry moves |
| Change `secret` | `move-secret`: copies the value to the new places. The next `rotate` syncs the consumers. The old places stay until `revoke_grace` ends. A place that another key lists now is not deleted |
| Remove `secret` | `move-secret`: deletes the value. `revoke_by_hand` names the key to revoke |
| `disabled: true` | `update-state`. Stops the reminders. The key stays active at the vendor |
| Delete the manifest | `delete`: deletes the secret fields, the GitHub secrets and the state. It keeps a field that another manifest lists. `plan` does not delete the key while such a field holds its value: write a new key there first. Counts against `max_deletes`. `revoke_by_hand` names the key to revoke |
| `rotate --now` | Error. Make the key at the vendor and run `put` |
