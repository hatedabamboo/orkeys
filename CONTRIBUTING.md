# Contributing

## Build and check

Run `make check` and `make lint` before you open a PR.

```sh
make            # build ./orkeys
make check      # gofmt check, go vet, tests (GOTEST_FLAGS=-race for the race detector)
make lint       # golangci-lint
make vuln       # govulncheck
make release    # cross-compile into dist/
make snapshot   # local GoReleaser build, no publish
make help       # all targets
```

Layout:

| Path | Contents |
|---|---|
| `internal/openrouter` | HTTP client for the OpenRouter Management API |
| `internal/deepinfra` | HTTP client for DeepInfra API tokens and key limits |
| `internal/openai` | HTTP client for the OpenAI Admin API: project keys, service accounts, costs |
| `internal/fal` | HTTP client for the fal.ai Platform API: keys, usage |
| `internal/elevenlabs` | HTTP client for the API keys of an ElevenLabs service account |
| `internal/gemini` | client for the Gemini API keys of a Google Cloud project: API Keys API, last use from Cloud Monitoring, Google credentials |
| `internal/spend` | spend per key in the current UTC day, week and month, from daily costs (OpenAI, fal.ai) |
| `internal/httpx` | JSON over HTTP with retries: reads on network errors, 408, 429 and 5xx; writes on 429 |
| `internal/nullable` | request fields that are absent, null or set |
| `internal/provider` | common interface, optional `Limiter` and `Disabler`, and registry of the providers; `void.go` is the provider without an API |
| `internal/provider/providertest` | contract test that every provider adapter passes |
| `internal/manifest` | inventory loading and validation; consumer types in `consumer.go` |
| `internal/state`, `internal/secrets` | state and secret store interfaces |
| `internal/vault`, `internal/s3store`, `internal/awssm`, `internal/backend` | Vault KV v2, S3, Secrets Manager, and the factory that picks them |
| `internal/engine` | plan, apply, rotate, request, issued, revoke, state listing, hygiene, import; consumer drivers in `consumers.go`, recovery in `recover.go`, `void` keys and `put` in `void.go` |
| `internal/exporter` | Prometheus metrics |
| `internal/kube`, `internal/deliver`, `internal/github` | kubectl, age delivery, org membership, Actions secrets |
| `internal/cli` | cobra commands: `openrouter.go`, `deepinfra.go`, `openai.go`, `fal.go`, `elevenlabs.go`, `keys.go`, `inventory.go`, `put.go`, `exporter_cmd.go`; wiring in `wire.go`, output in `render.go`, event webhook in `webhook.go`, log setup in `logging.go` |
| `examples/inventory` | example inventory repository with rotate and hygiene workflows; a test keeps it valid |
| `internal/values` | input parsing and formatting |

## Documentation

The user documentation is in [`docs/`](docs). The `Wiki` workflow copies it to the
[wiki](https://github.com/hatedabamboo/orkeys/wiki) after each merge to `main`. Do not edit the wiki directly: the
next sync overwrites it.

- One file is one wiki page. The file name is the page name: `docs/Key-Manifest.md` is the page `Key-Manifest`.
- Link to a page by its name, without `.md`: `[Rotation](Rotation)`, `[Kinds](Policy#kinds)`.
- Link to files in the repository with a full URL.
- Add a new page to `docs/_Sidebar.md` and `docs/Home.md`.

## Adding a provider

1. Add an HTTP client package (`internal/<name>`) on `internal/httpx`.
2. Add an adapter in `internal/provider` that implements `Provider`. Implement `Limiter` only if the provider has a
   per-key limit, and `Disabler` only if it can disable keys. Set `Caps` to match: `New` refuses a mismatch.
   If the API cannot create keys, set `Caps.ManualCreate` and implement `KeyIdentifier`: it returns the provider ID
   of a key value. Without it, `New` refuses the adapter.
3. Add an `Info` to `registry`: `Options` for settings beyond `base_url` and `workspace`, `CheckScopes` for scopes
   that orkeys must not request.
4. Add a fake of the API that keeps keys in memory, and run `providertest.Run` against the adapter (see
   `internal/provider/conformance_test.go`).
5. Add the provider to the support tables in `docs/Provider-Support.md`. A provider command (`orkeys <name> ...`) is optional:
   `orkeys keys -p <name>` works without one.

## Adding a consumer type

1. Add a spec type in `internal/manifest/consumer.go` with `yaml` tags and a `Validate` method, and add it to
   `consumerTypes`. A spec that orkeys writes the key to implements `PushSpec` (`TargetID`); a spec that reads the
   secrets store implements `NotifySpec` (`Workloads`).
2. Add a driver in `internal/engine` that implements `Pusher` or `Notifier`, and register it in
   `internal/cli/wire.go`. Push targets are recorded in the state under `<type>/<target ID>`, so orkeys can delete
   them after the manifest is gone.
3. Add a row to the field table in `docs/Key-Manifest.md`.

## Releasing

1. Bump `VERSION` with `make bump-patch`, `make bump-minor` or `make bump-major`.
2. Add a `## vX.Y.Z (YYYY-MM-DD)` section to `CHANGELOG.md` with the changes and their commits.
3. Merge to `main`. The Release workflow tags the commit with the content of `VERSION`, builds the binaries and
   creates the GitHub release.
