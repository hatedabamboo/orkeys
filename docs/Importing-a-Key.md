A key made outside orkeys (for example in the provider dashboard) can be managed like any other key. orkeys adopts it
instead of creating a new one. orkeys never revokes or disables a key that has no manifest.

1. Run `orkeys import`. It prints a manifest for each provider key without state, with `import.id` and `import.name`
   filled in and the current limit as `budget`. It also fills in these fields when it can find one value:
   - `name`, `env` and the team in the file path: from the provider key name, when it matches `naming` and the
     `name_prefix` of a team and an env. orkeys removes the `.YYYYMMDD` suffix that it gives to the keys it makes.
     The longest prefix wins: `prod-chat-core-x` is a key of team `chat-core`, not of team `chat`.
   - `kind`: when only one kind without `source: request` allows the provider.
   - `scopes`: the scopes or permissions at DeepInfra, OpenAI and ElevenLabs. Scopes that a manifest does not allow
     show as a comment.
2. Write the current key value to `secret.path` (field `secret.field`, default `api_key`). With a list of places,
   write it to the first place; `apply` copies it to the others. orkeys cannot read a key value from the provider.
3. Save the manifest as `teams/<team>/<name>.yaml`, fill in the `TODO` fields and open a PR.

```yaml
name: prod-search-api
kind: production
provider: openrouter
env: prod
description: Search API
import:
  id: 3f2a9c1b7e04d5a6...
  name: search-api          # current name at the provider
budget: {reset: monthly, limit: 500}
secret: {path: secret/llm/prod/search/api}
```

`plan` shows `import` and checks that a key with `import.id` exists, has the name `import.name`, and is not managed yet.
`apply` reads the secret and fails if the field is empty, sets `budget` at the provider, and saves the state. It
creates no key and restarts nothing. The key expires at import time + `ttl`, or earlier if the provider has an earlier
expiry. From then on the key rotates like any other key. After the import, the `import` block has no effect; you can
delete it.
