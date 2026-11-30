Inventory mode needs two stores:

- **State** (`state`). One entry per key: provider key ID, expiry, rotation progress, keys waiting for revoke,
  owner and purpose of requested keys. Without it, orkeys cannot link a manifest to a provider key.
  - `vault://<mount>/<path>`: Vault KV v2, one secret per key.
  - `s3://<bucket>/<prefix>`: one JSON object per key, `<prefix>/<key name>.json`.
  - Each write is conditional: Vault check-and-set on the version, S3 `If-Match` on the ETag (`If-None-Match` for a
    new key). A write over a state that changed since it was read fails, and orkeys does not retry it.
  - Each state has a `schema` version. orkeys refuses to run with a state from a newer orkeys: an older build would
    drop the fields that it does not know. Upgrade all runners (CI and laptops) together.
  - `.heartbeat` holds the time of the last successful `apply`, `rotate`, `hygiene`, `request` and `revoke`. The
    exporter shows it as `orkeys_last_success_timestamp_seconds`.
  - `.policy` holds a copy of `policy.yaml` (`.policy.json` in S3). A successful `apply` writes it when the file
    changed, also when the plan is empty. A failed write fails `apply`, after the key changes. The exporter reads
    this copy, so it needs no second copy of the file.
  - Keep the history: turn on S3 bucket versioning, or keep `max_versions` above 1 on the Vault KV mount. It is the
    audit trail and the way back after a bad change.
- **Secrets** (`secrets`). Manifest keys, and by default the provider management keys.
  - `vault`: Vault KV v2. A path is `<mount>/<path>`; fields are secret fields. Manifest keys get custom metadata
    per field: `orkeys-key.<field>`, `orkeys-key-id.<field>`, `orkeys-team.<field>`. Field writes and deletes use
    check-and-set, so a change by another client between the read and the write is not lost.
  - `aws`: AWS Secrets Manager. A path is the secret name; the value is a JSON object, fields are its keys.
    Manifest keys get the same names as tags. A field name has only letters, digits, spaces and `_.:/=+-@`. A secret
    deleted by orkeys keeps a 7-day recovery window. When orkeys writes to a secret in that window, it restores the
    secret and writes only the new field.
  - A field name has at most 114 characters: Vault metadata keys and AWS tag keys have at most 128.
  - Two keys can use the same path with different fields. Each field has its own metadata.
  - orkeys up to v0.4.1 wrote one set of metadata per secret (`orkeys-key-id` without a field). orkeys reads it for
    a field that has no metadata of its own. The next write to the secret removes it.
  - `plan` reads `orkeys-key-id.<field>` of each place. When a place holds another key than the state, `plan` shows
    `reissue`: orkeys writes a new key to all places. orkeys writes the value before the metadata, so the metadata
    always names the key in the field.

S3 and Secrets Manager together let orkeys run with no Vault.

| Works without stores | Needs the stores |
|---|---|
| `validate`, and the provider commands (`orkeys or ...`, `orkeys di ...`) | `plan`, `apply`, `rotate`, `request`, `issued`, `revoke`, `state`, `import`, `hygiene`, `unlock`, `exporter` |

Read-only commands (`plan`, `issued`, `import`) need read access to the state and to the management keys. `state`
needs read access to the state only.

## Credentials

| Variable | Used by | Purpose |
|---|---|---|
| `VAULT_ADDR`, `VAULT_NAMESPACE` | Vault stores | Vault address and optional namespace |
| `VAULT_TOKEN` | Vault stores | Vault token. Or `VAULT_ROLE_ID` + `VAULT_SECRET_ID` (AppRole, mount `VAULT_APPROLE_MOUNT`, default `approle`), or `VAULT_K8S_ROLE` (Kubernetes auth, mount `VAULT_K8S_MOUNT`, default `kubernetes`) |
| `VAULT_CLIENT_CERT`, `VAULT_CLIENT_KEY` | Vault stores | PEM client certificate and key for mTLS (for example, Vault behind Teleport app access). Set both or none |
| `VAULT_CACERT` | Vault stores | PEM CA bundle for the Vault server, added to the system CAs |
| `AWS_REGION`, `AWS_PROFILE`, ... | S3 and Secrets Manager | Standard AWS SDK credential chain: env vars, profile, web identity (GitHub OIDC), pod role |
| `ORKEYS_<PROVIDER>_KEY`, `ORKEYS_<PROVIDER>_SELF_ID` | all except validate | Management key and its ID; override `management_key`. Gemini: a service account key file (JSON), optional (see [Gemini](Gemini)) |
| `GOOGLE_APPLICATION_CREDENTIALS` | Gemini providers without a management key | Application Default Credentials. Also the gcloud credentials file and the metadata server |
| `GITHUB_TOKEN` | request, hygiene, plan | Team members from GitHub teams and org membership checks (`read:org`). Without it, `request` fails for a GitHub team, `hygiene` skips owner checks, `plan` skips team checks |
| `ORKEYS_GITHUB_SECRETS_TOKEN` | apply, rotate | Writes GitHub Actions secrets for `github` consumers and starts their `workflows`. Default: `GITHUB_TOKEN` |

AWS permissions: `s3:GetObject`, `s3:PutObject`, `s3:DeleteObject` on `<bucket>/<prefix>/*` and `s3:ListBucket` on the
bucket; `secretsmanager:GetSecretValue`, `DescribeSecret`, `CreateSecret`, `PutSecretValue`, `TagResource`, `UntagResource`,
`DeleteSecret`, `RestoreSecret` on the secrets orkeys reads and writes. The exporter needs only `s3:GetObject`, `s3:ListBucket` and
`GetSecretValue`.

## Locking

`apply`, `rotate`, `request`, `revoke` and `hygiene` (without `--dry-run`) hold a lock on the state, the same way Terraform's S3
backend does with `use_lockfile`:

- **S3:** orkeys creates `<prefix>/.lock` with a conditional write (`If-None-Match: *`). A second writer gets
  `412 Precondition Failed`. Renew and takeover use `If-Match` with the ETag. This is not S3 Object Lock, which is
  write-once retention, not a mutex.
- **Vault:** orkeys creates `<path>/.lock` with check-and-set (`cas=0` creates only if absent; `cas=N` updates only
  version N).

The lock lives 15 minutes and the holder renews it every 5 minutes. A crashed run's lock expires, and the next run
takes it over. If the lock is held, a run waits up to `--lock-wait` (default 5m), then fails with the holder, the
operation and the lock ID. `orkeys unlock` shows the lock; `orkeys unlock <id>` removes it. `apply` holds the lock
across plan, confirmation and apply.

If a holder loses its lock, it stops and writes no more state. The lease also counts as lost when renewals fail (a
store outage) until 2.5 minutes before the lock expires: another run can take an expired lock, so the holder stops
first. After a failed renewal, orkeys tries again every minute.

Limit: release reads the lock and then deletes it. Neither store has a conditional delete here, so a release that
races with a takeover of an expired lock can remove the new holder's lock.
