```yaml
team: search                         # must match the directory name
channels:
  notifications: "#search-notifications"   # info events; alerts of keys of source: request kinds
  alerts: "#search-alerts"                 # alerts of keys of source: manifest kinds
github_team: search-eng             # optional; GitHub team slug if it is not the team name
# members: [alice, bob]              # optional; static GitHub logins instead of a GitHub team
```

| Event level | Key kind `source` | Channel |
|---|---|---|
| `info` | all | `channels.notifications` |
| `alert` | `request` | `channels.notifications` |
| `alert` | `manifest` | `channels.alerts` |

`kinds.<kind>.alert_channel` is deprecated. orkeys ignores it and prints a warning.

Members of a team may request keys. orkeys reads them from one of two places:

- **GitHub team (default).** Without `members`, orkeys uses the team `github.com/orgs/<github.org>/teams/<slug>`.
  The slug is `github_team`, or `team` if `github_team` is not set. Members of child teams count. Pending invitations
  do not count. This needs `github.org` and `GITHUB_TOKEN` with `read:org`.
- **Static list.** `members: [alice, bob]` sets the GitHub logins in the file. No token is necessary.

`members` and `github_team` together are an error. `validate` does not use the network. `plan` warns about a GitHub
team that does not exist, if `GITHUB_TOKEN` is set.

Channels are optional. orkeys sends nothing itself: it puts the channel on events and metrics, so a downstream
service (Alertmanager, a CI step, a bot) can route them.
