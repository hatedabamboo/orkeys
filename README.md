# orkeys

[![Release](https://img.shields.io/github/v/release/hatedabamboo/orkeys)](https://github.com/hatedabamboo/orkeys/releases)
[![Go Reference](https://pkg.go.dev/badge/github.com/hatedabamboo/orkeys.svg)](https://pkg.go.dev/github.com/hatedabamboo/orkeys)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

`orkeys` (pronounced "ORKies") is IaC for LLM API keys. You describe keys in YAML, and orkeys creates, limits,
rotates and revokes them at the provider, and delivers them to the services that use them.

Full documentation: [wiki](https://github.com/hatedabamboo/orkeys/wiki).

## Features

- One CLI for OpenRouter, OpenAI, ElevenLabs, fal.ai, DeepInfra and Gemini keys: list, create, limit, disable, delete.
- Keys as code: one YAML manifest per key in a git repository. `plan` shows the changes, `apply` makes them.
- Secrets in Vault or AWS Secrets Manager. State in Vault or S3.
- Delivery to consumers: Kubernetes External Secrets with rollout restart, and GitHub Actions secrets.
- Rotation before expiry. orkeys revokes the old key only after the consumers stop using it.
- Self-service keys: a team member requests a short-lived key, and orkeys encrypts it to their GitHub SSH key.
- Prometheus exporter for spend, budget, expiry and rotation state.
- Events as JSON for your alerts and chat bots. orkeys sends no notifications itself.

## Provider support

Providers do not have the same APIs, so orkeys cannot do the same things with each one.

| Provider | Create | Per-key limit | Disable | Rotate | Spend |
|---|---|---|---|---|---|
| OpenRouter | yes | yes | yes | yes | yes |
| OpenAI | yes | no, metric only | no | yes | yes |
| ElevenLabs | yes, for one service account | yes, in credits | yes | yes | yes, from credits |
| fal.ai | no, a person makes the key | no, metric only | no | by hand, orkeys revokes the old key | yes, an estimate |
| DeepInfra | yes | no, metric only; set in the dashboard | no, dashboard only | yes | yes, this month |
| Gemini (Google AI Studio) | yes, in one Google Cloud project | no, metric only | no | yes | no, last use only |

Vendors without a key API: a provider of type `void`. orkeys tracks the expiry and delivers the value that a person
enters. See [Provider support](https://github.com/hatedabamboo/orkeys/wiki/Provider-Support) for the full tables.

## Install

Go 1.24 or later:

```sh
go install github.com/hatedabamboo/orkeys@latest
```

Binaries for Linux, macOS and Windows are in [Releases](https://github.com/hatedabamboo/orkeys/releases).

Container image (distroless, no `kubectl`):

```sh
docker pull ghcr.io/hatedabamboo/orkeys:latest
```

## Quick start: provider commands

Provider commands change keys at one provider directly. They need only a management key in the environment.

```sh
export OPENROUTER_MANAGEMENT_API_KEY=...
orkeys or list                                                   # active keys with limit and spend
orkeys or create --name ci --limit 20 --limit-reset monthly --expires 90d
orkeys or disable ci
orkeys or delete ci -y
```

Commands: `orkeys openrouter` (`or`), `orkeys openai` (`oa`), `orkeys elevenlabs` (`el`), `orkeys fal`,
`orkeys deepinfra` (`di`). Gemini keys use `orkeys keys -p <provider>`. Each provider page in the wiki lists its variables and limits.

## Quick start: inventory mode

`apply`, `rotate` and `hygiene` create and revoke real keys. Run `plan` first and read the output.

An inventory repository holds `policy.yaml` and one manifest per key:

```
policy.yaml                 providers, kinds, envs, stores
teams/<team>/team.yaml      team channels and members
teams/<team>/<key>.yaml     one key per file
```

```yaml
name: prod-search-embeddings
kind: production
provider: openrouter
env: prod
description: Query rewriting for the search API.
budget: {reset: monthly, limit: 1000}         # limit at the provider
secret:
  path: secret/llm/prod/search/embeddings     # orkeys writes the key here
consumers:
  - type: eso                                 # force-sync the ExternalSecret, then restart
    cluster: prod-eu
    namespace: search
    externalsecret: search-llm
    restart: [deployment/search-api]
```

```sh
orkeys validate --repo .     # check the manifests; needs no credentials
orkeys plan --repo .         # show the changes
orkeys apply --repo .        # create, update and revoke keys
orkeys rotate --repo .       # rotate keys before expiry; run it hourly
```

Copy [`examples/inventory`](examples/inventory) to start. It has GitHub Actions workflows for `rotate` and
`hygiene`. Read [Inventory mode](https://github.com/hatedabamboo/orkeys/wiki/Inventory-Mode) before the first
`apply`.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE)
