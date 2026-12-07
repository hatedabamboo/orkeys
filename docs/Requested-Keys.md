Keys of a kind with `source: request` have no manifest. A team member requests one with a purpose. orkeys checks the
kind limits per person and keeps owner, team and purpose in the state. Alerts go to the team
`channels.notifications`. At expiry, `rotate` revokes the key and deletes its state; there is no renewal. If the kind has
`notify_before`, orkeys emits `expiry_notice` that long before expiry.

A manifest can use the same kind. That key is not a requested key: `apply` creates it and writes it to `secret`.
`rotate` revokes it at expiry. See [Policy](Policy#kinds).

To revoke a requested key before expiry, run `orkeys revoke <name>`. Get the name from `orkeys issued`. Do not use
`orkeys or delete` for this: it deletes the provider key and keeps the state, and the key still counts against
`max_active` and `max_total_limit` until it expires. If the provider key is already deleted, `orkeys revoke` removes the
state. `orkeys revoke` refuses manifest keys: delete the manifest or set `disabled: true`.

orkeys finds the team of `--user` in `members` or in the GitHub team. If the user is in more than one team, `request`
fails and lists the teams: give one with `--team <name>`. With `--team`, orkeys checks only that team. A missing
GitHub team or a missing `GITHUB_TOKEN` is an error, not "not a member".

The keys are not stored in the secrets store. orkeys encrypts them with `age` to the owner's SSH keys
(`ssh-ed25519` or `ssh-rsa`) from `<github.keys_url>/<login>.keys` and writes `<name>.age` to `--out`.
Decrypt with `age -d -i ~/.ssh/id_ed25519 <file>`.

## Hygiene

`hygiene` revokes requested keys whose owner is not in `github.org`. GitHub answers 404 both for "not a member"
and for a wrong org name or a token without access, so before any revoke orkeys checks that the org exists and that
at least one team member (from `members` or from the GitHub team) is reported as a member. A GitHub team that does
not exist also stops the check. If not, it revokes nothing and fails. A user who renamed
their GitHub login is reported as gone; they can request a new key. Run `--dry-run` first.
