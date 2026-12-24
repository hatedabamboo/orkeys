orkeys does not send notifications. Commands that change keys (`apply`, `rotate`, `request`, `revoke`, `hygiene`) emit
**events**, and you route them with the tool you already have.

- Text mode (default): each event is one line on stdout, for example
  `[alert] rotation_failed prod-search-embeddings: rotation failed: ...`. Progress logs go to stderr.
- `--events-file` and `--events-webhook` get each event at the time it happens. See the global flags under
  [Commands](Inventory-Mode#commands). Use them in CI: a run that is killed prints no JSON document.
- JSON mode (`-o json` or `--json`): the command prints one JSON document on stdout at the end, also when it fails:

```json
{
  "plan": { "actions": [ ... ] },
  "events": [
    {
      "time": "2026-11-06T12:00:00Z",
      "level": "alert",
      "type": "rotation_failed",
      "key": "prod-search-embeddings",
      "kind": "production",
      "team": "search",
      "provider": "openrouter",
      "channel": "#search-alerts",
      "message": "rotation failed: ...; the old key stays active; after the fix run: orkeys rotate --retry prod-search-embeddings",
      "run_url": "https://github.com/acme/keys/actions/runs/123"
    }
  ],
  "error": "1 key failed"
}
```

The result key depends on the command: `plan` (apply), `issued` (request), `revoked` (revoke), `findings` (hygiene);
`rotate` has only `events`. `apply -o json` and `revoke -o json` need `--yes`. The exit code is 1 when `error` is set.

| Event `type` | Level | When |
|---|---|---|
| `key_issued` | info | A key was created |
| `key_imported` | info | An existing provider key was adopted |
| `key_tracked` | info | `apply` saved the state of a key with `track_only: true`, or registered a `void` key |
| `key_untracked` | info | `apply` removed the state of a tracked key whose manifest is gone. The key stays at the provider |
| `key_revoked` | info | A key was revoked (manifest removed, expired, owner left, `orkeys revoke`) |
| `key_disabled` | info | A key was disabled (`disabled: true` in the manifest) |
| `key_enabled` | info | A disabled key was enabled again (`track_disabled: true`) |
| `rotation_started` | info | A new key was written; consumers sync next. Level `alert` when orkeys issued the key because an earlier run stopped before it wrote its key to the secrets |
| `rotation_synced` | info | Consumers use the new key; the old key will be revoked after `revoke_grace` |
| `old_key_revoked` | info | The old key of a rotation was revoked |
| `old_key_recheck` | info | The old key was used after the switch. orkeys revokes it after `recheck_grace` if it is not used again |
| `expiry_notice` | info | A self-service key or a manifest key of a `source: request` kind expires within `notify_before`, or a `void` key within `rotate_before` |
| `rotation_failed` | alert | A consumer did not sync or restart; the old key stays active |
| `old_key_in_use` | alert | The old key was used after the switch, and again after `recheck_grace`; it is not revoked |
| `consumers_synced` | info | `apply` wrote or deleted push consumer targets (GitHub Actions secrets) |
| `consumers_sync_failed` | alert | A push consumer write or delete failed; the next `apply` tries again |
| `key_expired` | alert | A `void` key is past its expiry. Once a day until `orkeys put` |
| `value_missing` | alert | A `void` key with `secret` has no value. Once a day until `orkeys put` |
| `revoke_by_hand` | alert | orkeys does not use an old `void` key any more, or `apply` forgot a key of a provider that is gone from `policy.yaml`. Revoke it at the vendor |

`level` picks `channel`: `info` uses the team's `channels.notifications`, `alert` uses `channels.alerts`.
`run_url` is set when orkeys runs in GitHub Actions.
