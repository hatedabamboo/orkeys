Limits:

- `ignore_unmanaged` takes key IDs only. Key names are not unique at the providers, so a name does not identify a key.
- An ignored key has no state and no metrics. orkeys does not see its spend.
- The management key secret cannot set these options. Set them in `policy.yaml`.

`plan` lists provider keys that have no state, and the exporter counts them in `orkeys_unmanaged_keys`. Use an alert
rule on this metric to find keys made outside orkeys. Use the options of each provider to change what they report:

| Option | Default | Meaning |
|---|---|---|
| `report_unmanaged` | `true` | `false`: `plan` does not show keys of this provider without state, and the exporter does not export `orkeys_unmanaged_keys` for it. `orkeys import` still prints them |
| `ignore_disabled` | the opposite of `track_disabled` | `true`: `plan`, `orkeys import` and the exporter skip keys that are disabled at the provider |
| `ignore_unmanaged` | | Key IDs that `plan`, `orkeys import` and the exporter never report |

```yaml
providers:
  openrouter:
    management_key: secret/orkeys/providers/openrouter
    options:
      ignore_disabled: true                  # skip keys disabled at OpenRouter
      ignore_unmanaged:
        - 3f2a9c1b7e04d5a6...                # CI key of the platform team, managed in Terraform
  openai:
    management_key: secret/orkeys/providers/openai
    options:
      project: proj_abc123                   # the project that holds the keys
      report_unmanaged: false                # other teams make keys in this project
```

The key ID is the OpenRouter key `hash`, the DeepInfra token ID, the OpenAI key ID, the fal.ai `key_id`, the ElevenLabs `key_id` or the last part of the Gemini key `name`. `orkeys keys -p <provider> list`
and the `plan` output show it. A disabled key is an OpenRouter key with the disabled flag, a DeepInfra key disabled in
the dashboard or with a limit of 0, an OpenAI key with inactive project access, or an ElevenLabs key with `is_disabled`.

`plan` shows a warning for an ID in `ignore_unmanaged` that is not at the provider or that has state. Remove such
entries.
