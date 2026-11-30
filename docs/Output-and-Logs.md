## Output

`-o table` (default), `-o wide` or `-o json`. `--json` is a shorthand for `-o json`.
JSON output holds the full API objects. `create --json` includes the secret in `key`.

## Value formats

| Flag | Format |
|---|---|
| `--limit` | USD amount, or `none` to remove the limit |
| `--limit-reset` | OpenRouter only: `daily`, `weekly`, `monthly` or `none`. Resets happen at midnight UTC |
| `--expires` | OpenRouter, OpenAI, fal.ai and ElevenLabs: duration (`30d`, `2w`, `12h`), date (`2027-12-31`, midnight UTC) or RFC 3339 |

## Behavior

- `delete` asks for confirmation. Without a terminal it refuses to run unless you pass `--yes`.
- `delete`, `enable` and `disable` take more than one key. `delete` finds all the keys before it deletes any.
- Writes (create, update, delete) retry only on HTTP 429. A timeout or a 5xx on a write can come after the provider
  did the work, so orkeys does not send the write again.
- Reads (GET) retry on network errors, HTTP 408, 429 and 5xx. Each request has up to 5 tries.
- The wait before a retry comes from `Retry-After`, `x-ratelimit-reset-requests` (OpenAI) or `X-RateLimit-Reset`
  (OpenRouter). Without these headers, the wait starts at 5 seconds for 429 and 1 second for other errors, and
  doubles at each retry. One wait is at most 60 seconds. Each retry writes a `WARN` log record to stderr.
- Exit code is `0` on success and `1` on any error.

## Debug logs

Debug logs show URLs, secret paths, key names and key IDs. Keep them out of public CI logs if these names are
private.

`--debug` (or `ORKEYS_DEBUG=true`) writes debug logs to stderr. It works with all commands. `--log-format json` writes
them as JSON records. The flag has priority over the env.

Debug logs show:

- each HTTP call to a provider, Vault and GitHub: method, URL without the query, status, attempt, time, retries;
- each AWS call: service, operation, time, error;
- each `kubectl` call: arguments, exit code, time; each poll of an ExternalSecret;
- the state lock: acquire, wait, renew, release;
- the inventory files that orkeys reads, and the state and secrets backends;
- the steps of `plan`, `apply`, `rotate`, `request` and `hygiene`: the data of each key, the decision, the secret
  writes, the consumer syncs, the revoke checks;
- the exporter polls and the scrapes.

Debug logs do not show key values, management keys, tokens, request and response bodies, URL queries or the
`--events-webhook` URL.

## Shell completion

```sh
orkeys completion zsh  > "${fpath[1]}/_orkeys"
orkeys completion bash > /etc/bash_completion.d/orkeys
orkeys completion fish > ~/.config/fish/completions/orkeys.fish
```
