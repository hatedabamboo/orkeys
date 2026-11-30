`orkeys` manages LLM provider API keys: OpenRouter, DeepInfra, OpenAI, fal.ai, ElevenLabs and
Gemini (Google AI Studio). The
[README](https://github.com/hatedabamboo/orkeys#readme) has the install steps and a quick start. These pages are the
full reference.

## Providers

- [Provider support](Provider-Support): what each provider can do in provider commands and in inventory mode
- [OpenRouter](OpenRouter), [DeepInfra](DeepInfra), [OpenAI](OpenAI), [fal.ai](fal-ai), [ElevenLabs](ElevenLabs),
  [Gemini](Gemini):
  credentials, commands and API limits
- [Output and logs](Output-and-Logs): output formats, value formats, retries, debug logs, shell completion

## Inventory mode

- [Inventory mode](Inventory-Mode): commands, global flags, apply safety, repository layout
- [Policy](Policy): `policy.yaml`, providers, kinds
- [Teams](Teams): `team.yaml`, channels, members
- [Key manifest](Key-Manifest): manifest fields, secrets, consumers
- [GitHub Actions secrets](GitHub-Actions-Secrets): the `github` consumer and workflow runs
- [Disabling a key](Disabling-a-Key), [Importing a key](Importing-a-Key), [Tracking a key](Tracking-a-Key)
- [Keys without an API](Keys-Without-an-API): `void` providers and `orkeys put`
- [Keys without a manifest](Keys-Without-a-Manifest): unmanaged keys
- [Rotation](Rotation): how `rotate` replaces a key and revokes the old one
- [Requested keys](Requested-Keys): self-service keys and `hygiene`
- [Events](Events): JSON output and event types
- [Storage and credentials](Storage-and-Credentials): state and secrets stores, env vars, locking
- [Exporter](Exporter): Prometheus metrics, containers
