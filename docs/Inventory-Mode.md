Inventory mode manages keys of all providers from a git repository of YAML manifests. orkeys makes the
providers, a secrets store and Kubernetes match the manifests, rotates keys before they expire, issues short-lived
self-service keys, and exports spend and expiry as Prometheus metrics.

[Provider support](Provider-Support) shows what works for each provider.

To start, copy [`examples/inventory`](https://github.com/hatedabamboo/orkeys/tree/main/examples/inventory) and run `orkeys validate --repo <dir>`.
[`examples/inventory/.github/workflows`](https://github.com/hatedabamboo/orkeys/tree/main/examples/inventory/.github/workflows) has GitHub Actions workflows for
`rotate` (hourly) and `hygiene` (weekly). They log in to Vault with AppRole and write the events to the run summary.

## Commands

| Command | What it does |
|---|---|
| `orkeys validate` | Check the repository against `policy.yaml` and the rules below. Needs no credentials |
| `orkeys plan` | Show the changes. `--markdown` for a PR comment, `--json` for scripts, `--out <file>` to save the plan for `apply --plan` |
| `orkeys apply` | Create, update and revoke keys; write manifest keys to the secrets store. Asks for confirmation; `--yes` in scripts. Refuses more than `max_deletes` revokes without `--allow-deletes <n>`. With `--plan <file>`, applies only if the plan is the same as the saved one |
| `orkeys rotate` | Rotate manifest keys before expiry, sync External Secrets, restart the listed workloads, revoke old keys after the grace period. Expire requested keys. Run it on a schedule (for example hourly) |
| `orkeys rotate --now <key>` | Rotate a manifest key now |
| `orkeys rotate --retry <key>` | Retry a failed rotation |
| `orkeys rotate --only <key>` | Process only these keys |
| `orkeys put <key>` | Write a new value of a `void` key from stdin. `--issued <date>` sets the creation date. The next `rotate` syncs the consumers. See [Keys without an API](Keys-Without-an-API) |
| `orkeys request --user <login> --kind <kind> --provider <name> --purpose <text>` | Issue a key of a kind with `source: request`, encrypted to the user's GitHub SSH keys. Optional `--limit` and `--ttl`, up to the kind maximum |
| `orkeys issued` | List active requested keys with owner, purpose, spend and expiry. Filters: `--team`, `--owner`, `--kind`. `--markdown` for a table |
| `orkeys revoke <name>...` | **Revokes keys.** Revoke requested keys before they expire: deletes the provider key, the secret fields and the GitHub secrets, and removes the state. Optional `--reason`. Asks for confirmation; `--yes` in scripts |
| `orkeys state [name]` | List the keys in the state store with source, owner, key ID, limit, expiry and rotation. Filters: `--team`, `--kind`, `--owner`, `--provider`, `--source`. With a name, print that state entry as JSON. Needs no management keys |
| `orkeys import` | Print a manifest with an `import` block for each provider key that orkeys does not manage. Fills in `name`, `env`, `kind`, `scopes` and the team when the key and `policy.yaml` give them. `--track-only`: print manifests with `track_only: true` and no `secret` |
| `orkeys hygiene` | **Changes keys** unless you pass `--dry-run`: revokes keys of people who left the GitHub org, lists unused keys |
| `orkeys unlock [id]` | Show the state lock, or remove it by ID after a crashed run |
| `orkeys exporter` | Serve spend, limits, expiry and rotation state as Prometheus metrics |
| `orkeys keys -p <provider> list\|create\|set-limit\|disable\|enable\|delete` | Manage keys of one provider of `policy.yaml` directly. Changes no state: `plan` shows keys made here as unmanaged |

Point orkeys at the repository with `--repo` or `ORKEYS_REPO`.

Global flags for inventory commands:

| Flag | Env | Meaning |
|---|---|---|
| `--events-file <path>` | `ORKEYS_EVENTS_FILE` | Append each event to the file as one JSON line, at the time of the event. A killed run keeps its events |
| `--events-webhook <url>` | `ORKEYS_EVENTS_WEBHOOK` | POST each event as JSON to the URL. orkeys tries 3 times. Errors do not show the URL |
| `--log-format text\|json` | | Progress logs on stderr as plain lines (default) or as JSON records. Debug logs use the same format |
| `--debug` | `ORKEYS_DEBUG` | Write debug logs to stderr. See [Debug logs](Output-and-Logs#debug-logs) |

### Apply safety

- `apply` refuses a plan that revokes or forgets more than `max_deletes` keys (default 3), before it changes anything. A
  checkout of the wrong branch or a missing `teams/` directory shows every key as removed. Check the plan, then run
  `apply --allow-deletes <n>`. `plan` shows a warning for such a plan.
- `plan --out plan.json` saves the plan with a fingerprint of its actions. `apply --plan plan.json` makes a new plan
  under the lock and stops if it differs from the saved one, so `apply` does only what the reviewer saw.
- When the run gets SIGINT or SIGTERM, orkeys starts no new action. The cleanup of a half-done action (delete a new
  key, restore a secret, save the state) still runs, for at most 30 seconds per step.

## Repository layout

```
policy.yaml                 global settings and rules
teams/<team>/team.yaml      team routing channels; members or a GitHub team
teams/<team>/<key>.yaml     one manifest key per file; file name = key name
```

Unknown fields are errors, so a typo does not pass silently.
