Limits first:

- Google has no per-key spend limit and no per-key spend data for API keys. Spend caps and rate limits apply to the
  whole Google Cloud project and billing account. In inventory mode, orkeys keeps `budget` only as a metric
  (`orkeys_key_budget_usd`). orkeys shows no spend for Gemini keys. To limit spend, set the monthly spend cap of the
  project in AI Studio (Spend page). Google marks it as experimental and has no API for it.
- An API key has no expiry and no disabled flag. orkeys rotates a key at `ttl` itself. When orkeys does not run, the
  key stays valid. `validate` rejects `disabled: true`.
- A delete is soft. Google keeps a deleted key for 30 days. In this time, a person can undelete it
  (`gcloud services api-keys undelete`).
- A key display name has at most 63 characters. orkeys names a new key `<name>.YYYYMMDD`, so a manifest name has at
  most 54 characters. A requested key name (`<kind>-<login>-<time>`) has at most 63.
- orkeys manages only keys that are restricted to the Gemini API (`generativelanguage.googleapis.com`). It does not
  list keys of other APIs in the same project, or keys without API restrictions, and it refuses to delete them. The
  Gemini API rejects requests from standard keys without API restrictions.
- A project has at most 300 API keys. During a rotation, a key has two values until orkeys revokes the old one.
- The last use comes from Cloud Monitoring (`request_count`, label `credential_id` = `apikey:<uid>`). It is up to
  5 minutes late. Cloud Monitoring shows a request up to about 4 minutes after it. A use older than 7 days has a
  precision of one day. Cloud Monitoring keeps the data for 6 weeks.
- Cloud Monitoring cannot link some requests to a key. They have the `credential_id` `apikey:UNKNOWN`. Requests with
  a deleted key are likely in this group, so orkeys does not see a client that still uses a revoked key. `--debug`
  logs each `credential_id` that matches no key.
- Google blocks a key that it finds in public (`403`, "Your API key was reported as leaked"). The API Keys API does
  not show this state. Make a new key with `orkeys rotate --now <key>`.

orkeys manages the Gemini API keys of one Google Cloud project with the
[API Keys API](https://cloud.google.com/api-keys/docs/reference/rest). Each Gemini API key is an API key of a Google
Cloud project, also the keys that you make in Google AI Studio. AI Studio shows the keys that orkeys makes when the
project is in AI Studio (Projects, "Import projects").

There is no provider command (`orkeys gemini ...`). Use `orkeys keys -p <provider>` with a provider from
`policy.yaml`:

```sh
orkeys keys -p gemini list              # keys with creation time and last use
orkeys keys -p gemini create --name ci
orkeys keys -p gemini delete ci -y      # Google keeps the key for 30 days
```

## Credentials

The management key is a service account key file (JSON). Write the whole file to the field `key` of the
`management_key` secret, or put it in `ORKEYS_<NAME>_KEY`. orkeys accepts only the type `service_account` there.

Without a management key, orkeys uses
[Application Default Credentials](https://cloud.google.com/docs/authentication/application-default-credentials):

1. The file in `GOOGLE_APPLICATION_CREDENTIALS`. In GitHub Actions, `google-github-actions/auth` with Workload Identity
   Federation writes this file. No service account key is necessary.
2. The file of `gcloud auth application-default login`. For user credentials, orkeys sends the `quota_project_id` of
   the file as the quota project.
3. The service account of the workload, from the metadata server (GKE Workload Identity, Compute Engine).

Many organizations do not allow service account keys (`iam.disableServiceAccountKeyCreation`). Use Application
Default Credentials there.

The management identity needs these roles on the project:

| Role | Purpose |
|---|---|
| `roles/serviceusage.apiKeysAdmin` | List, create, read and delete API keys |
| `roles/monitoring.viewer` | Read the last use of each key (`monitoring.timeSeries.list`). Without it, `list` fails |
| `roles/iam.serviceAccountUser`, `roles/iam.serviceAccountApiKeyBindingAdmin` | Only with the option `service_account`: bind new keys to that service account |

Enable the API Keys API (`apikeys.googleapis.com`), the Cloud Monitoring API (`monitoring.googleapis.com`) and the
Gemini API (`generativelanguage.googleapis.com`) in the project. Google also needs the API Keys API and the Cloud
Monitoring API in the quota project of the credentials: the project of the service account, or `quota_project_id`
for user credentials. If the API is off there, Google answers `403` with "API Keys API has not been used in project
... before or it is disabled".

## Set up

1. Choose a project for the Gemini keys. A project only for these keys is easier to audit: its spend cap and rate
   limits then apply only to them.
2. Give the management identity the roles above.
3. Optional: create a service account with no IAM roles, for the option `service_account`.
4. Add the provider to `policy.yaml`:

```yaml
providers:
  - name: gemini
    kind: gemini
    management_key: secret/orkeys/providers/gemini                   # service account key file in the field key; omit for ADC
    options:
      project: acme-gemini                                           # the project that holds the keys
      service_account: gemini-keys@acme-gemini.iam.gserviceaccount.com   # binds each new key to this account
```

| Option | Required | Purpose |
|---|---|---|
| `project` | yes | Project ID or number that holds the keys. `workspace` also works |
| `service_account` | no | Email of a service account. orkeys binds each new key to it (an authorization key) |

The `management_key` secret can also hold `project` and `service_account`, and no `key`. Then orkeys uses Application
Default Credentials.

## Keys that orkeys makes

- orkeys restricts each new key to the Gemini API (`generativelanguage.googleapis.com`). It sets no application
  restriction.
- The key ID is `orkeys-` and 16 random hex digits. The display name is the key name. `list`, `plan` and `import`
  show the key ID. Keys made in AI Studio or by gcloud have a UUID as the key ID.
- With `service_account`, the key is bound to that service account. Google calls this an authorization key. AI
  Studio makes this type of key by default, with one new service account (`ais-gemini-key-...`) for each key. Google stops a leaked authorization key faster. The bound service
  account must have no IAM roles: a request with the key acts as that account. The organization policy
  `constraints/iam.managed.disableServiceAccountApiKeyCreation` blocks bound keys by default, and allows keys that
  are restricted only to the Gemini API. A change of `service_account` applies to new keys only. The next rotation
  binds the key of each manifest.
- The key value starts with `AIza`. Clients send it in the `x-goog-api-key` header.

## Gemini keys in inventory mode

| Feature | Gemini |
|---|---|
| `apply`: create a key | yes |
| `apply`: set the limit | no. The budget is only a metric |
| `apply`: `disabled: true` | no. `validate` rejects it |
| `apply`: revoke a deleted manifest | yes. Google keeps the key for 30 days |
| `budget.reset` | `daily`, `weekly`, `monthly`. Only a metric |
| `scopes` field | no |
| `rotate` | yes. No native expiry: orkeys revokes the old key itself |
| `request`, `revoke` | yes |
| `import`: adopt a key | yes. Write the value to `secret.path` first. The key must be restricted to the Gemini API |
| `track_only` | yes |
| `hygiene`: unused keys | yes. From Cloud Monitoring |
| `exporter` | budget, expiry, last use. No spend |
| Old key "still in use" check at revoke | last use after the switch, from Cloud Monitoring. A request counts also when it failed |
