1. When a manifest key is `rotate_before` (3d) from expiry, `rotate` creates a new key, saves the state with phase
   `issuing`, writes the key to all places in `secret`, and saves the state again without the phase. If a write
   fails, orkeys puts the old values back in the places it already wrote, deletes the new key and restores the state.
   If the run stops between the two state writes, the next `plan` shows `resume`, and the next `apply` or `rotate`
   finishes the change: it copies the new key from a place that has it, or, when no place has it, issues another key
   and treats the lost key as an old key.
2. For each `eso` consumer, it annotates the ExternalSecret with `force-sync` and waits until it is Ready with a newer
   `refreshTime`. Then it runs `kubectl rollout restart` and `rollout status` only for the targets in `restart`. A
   consumer with no `restart` is not restarted: use this for workloads that reload the secret by themselves (a mounted
   secret volume, or an app that reads Vault on each request). `direct` consumers (workloads that read the secrets
   store themselves) get no force-sync, only their `restart` targets. CronJobs are not restarted; the next run reads
   the new secret. `github` consumers get the new key written to their GitHub Actions secrets, and orkeys starts their `workflows`.
3. 15 minutes after the switch, a `rotate` run records the old key's usage (total usage on OpenRouter, spend this
   month on DeepInfra, OpenAI and fal.ai, spend in the billing period on ElevenLabs). OpenAI reports spend with a delay, so use a `revoke_grace` of at least 24h
   for OpenAI keys. Gemini has no spend per key: orkeys checks the last use from Cloud Monitoring. fal.ai does not document the delay of its usage estimate: use at least 24h for fal.ai keys too.
   After `revoke_grace` (24h), `rotate` compares it again. If the usage did not grow, orkeys revokes the old key. For
   OpenAI and Gemini keys a last use after the switch also counts as a use. OpenAI reports it without delay; Cloud
   Monitoring reports it about 4 minutes after the request, at most 5 minutes late.
   If the usage grew, orkeys does not revoke the old key yet. It sends `old_key_recheck`, records the usage as a new
   baseline and waits `recheck_grace` (24h). A consumer that missed the switch (a job that started before it, a late
   reload) stops in this time. After `recheck_grace`, `rotate` compares again. No new use: orkeys revokes the old key
   and no person must act. A new use: a consumer still has the old key. orkeys does not revoke it, marks the rotation
   as failed and sends `old_key_in_use`. If the spend went down (a new month started),
   orkeys records a new baseline and decides on the next run. If no run recorded the usage in between, the run at
   revoke time records it and the next run revokes. Run `rotate` hourly.
4. A failed rotation sends an alert and stops. Fix the cause, then run `orkeys rotate --retry <key>`. The old key stays
   active until then. `--retry` syncs the consumers again and starts a new wait: the usage check of step 3 records a
   new baseline. Only spend after the retry counts. The first use after the retry starts a new `recheck_grace` wait.

OpenRouter, OpenAI and ElevenLabs keys also get a native expiry at `ttl`. DeepInfra and Gemini keys have none; orkeys revokes them itself.
A fal.ai key has the expiry that the person set at fal.ai, if any.
