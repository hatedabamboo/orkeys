Limits:

- orkeys writes a second copy of the key into GitHub. GitHub secrets are write-only, so orkeys cannot read them back
  to check them. "Synced" means "the write succeeded".
- The token can write secrets in all the repos it can access. Give it access only to the repos in the manifests.
- If you control the workflows, prefer a `direct` consumer with no `restart`. Then the workflow reads Vault or AWS
  with GitHub OIDC (`hashicorp/vault-action`, `aws-actions/configure-aws-credentials`), and no copy exists.

A `github` consumer is a GitHub Actions secret. orkeys writes the key to it:

- `apply` writes it when it creates or imports the key.
- `plan` shows `sync-consumers` when the manifest adds a `github` consumer, or when a write failed before. `apply`
  writes the new secrets and deletes the secrets of removed `github` consumers.
- `rotate` writes the new key during the consumer sync. If a write fails, the rotation fails and the old key stays
  active. Fix the cause, then run `orkeys rotate --retry <key>`.
- When you delete the manifest, `apply` deletes the GitHub secrets first, then revokes the key.
- With `workflows`, orkeys starts a `workflow_dispatch` run of each listed workflow in `repo` after each write of
  the secret. See [Workflow runs](GitHub-Actions-Secrets#workflow-runs).

```yaml
secret:                             # one key in two places; each rotation updates both
  - path: kv/llm/prod/search/env
    field: api_key
  - path: kv/llm/staging/search/env
    field: OR_API_KEY
consumers:
  - type: github                    # repository secret
    repo: acme/search
    name: OPENROUTER_API_KEY
  - type: github                    # environment secret
    repo: acme/search
    environment: prod
    name: OPENROUTER_API_KEY
  - type: github                    # organization secret, visible to private repos
    org: acme
    name: SEARCH_OPENROUTER_KEY
```

The token is `ORKEYS_GITHUB_SECRETS_TOKEN`, or `GITHUB_TOKEN` if it is not set. It needs "Secrets: read and write"
on the repositories (fine-grained token or GitHub App), and "Organization secrets: read and write" for `org`. The
default `GITHUB_TOKEN` of a workflow cannot write secrets. A workflow that is running during a rotation keeps the old
value until its next run; `revoke_grace` covers this.

If a consumer still uses the old key after `revoke_grace`, its spend grows. orkeys waits `recheck_grace` once more
(`old_key_recheck`). If the spend grows again, orkeys does not revoke the old key (`old_key_in_use`). So a consumer without `restart` must pick up the new secret by itself.

Add, remove or change a place in `secret` to move a key: orkeys rotates it, writes the new key to all places in the
list, and removes the fields of removed places after the revoke. Delete the manifest to revoke the key; orkeys removes
only its own fields from the secrets.

## Workflow runs

Limits:

- `workflows` is for `repo` consumers only. Organization secrets have no repository to run a workflow in.
- The workflow must have a `workflow_dispatch` trigger. GitHub rejects `inputs` that the trigger does not declare.
- orkeys starts the run and does not wait for it. A failed run does not fail the rotation. Watch the run in GitHub.
- orkeys does not start runs when you add `workflows` to a consumer that already holds the current key. The first
  runs come with the next write: a rotation, or a change of `secret`.
- If one start fails, the retry starts all workflows of the consumer again, also the ones that started.
- Two `github` consumers with the same workflow start two runs.
- One consumer can list the same `workflow` more than once with another `ref` or other `inputs`. Each entry starts
  one run. Two entries with the same `workflow`, `ref` and `inputs` are an error. An error of a start names its
  entry: `workflows[1]`.

Use `workflows` when a deploy workflow reads the secret and the service gets the key only from a deploy. After each
write of the secret (create, import, rotation, reissue), orkeys starts a run of each workflow in the list:

```yaml
consumers:
  - type: github
    repo: acme/search
    name: OPENROUTER_API_KEY
    workflows:
      - workflow: deploy.yml            # file in .github/workflows, or a workflow ID
        ref: main                       # branch or tag to run on; default: the default branch
        inputs: {environment: prod}     # workflow_dispatch inputs; optional
      - workflow: deploy.yml            # same workflow again: a second run with other inputs
        ref: main
        inputs: {environment: canary}
      - workflow: smoke-test.yml        # runs on the default branch with no inputs
```

If a start fails, the write counts as failed. At `rotate`, the rotation fails and the old key stays active. Fix the
cause, then run `orkeys rotate --retry <key>`: orkeys writes the secret again and starts the workflows again. At
`apply`, the next `plan` shows `sync-consumers`.

The token needs "Actions: read and write" on the repository, in addition to "Secrets: read and write".
