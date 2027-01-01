# Personal vocabulary and automatic compaction

English · [简体中文](../zh/design/vocabulary.md)

Each user has one dictionary across devices. It serves three stages of [dictation](dictation.md). A recording pins one published dictionary revision for all three stages. Local TinyASR previews run independently of the dictionary.

## Where terms go

| Stage | Data used | Behavior |
| --- | --- | --- |
| Server ASR | A ranked subset of enabled terms within the provider's limits | Send only when the selected model and endpoint support hotwords or transcription context. Otherwise omit the parameter entirely and transcribe normally. |
| Server-side [ASR-Hotword](https://github.com/HaujetZhao/asr-hotword) | All enabled terms and aliases in the pinned revision | Match the raw ASR text by sound. Keep candidate spans and scores separate from the original text. |
| LLM editing | Relevant matches for the current transcript, within the prompt budget | Resolve ambiguity using the full session context. Keep the original wording when the evidence is weak. |

Both downstream stages work without ASR hints. For example, if ASR returns “push the code to Git tea”, a phonetic match can suggest “Gitea”. The LLM can accept it in that sentence and leave “tea” unchanged in “make some tea”. Never overwrite the stored ASR output with a proposed correction.

Dictionary capacity and model input limits are independent. Rank ASR hints before recognition using user priority, recent usage and correction value. Limit LLM hints to matches in the transcript. Never send the entire dictionary by default or truncate speech to fit more hints.

## Manual edits and background learning

Users can add, edit, disable or delete entries and aliases on the desktop. Sync manual edits automatically with [per-entry conflict detection](writing-preferences.md). Editing a learned entry by hand gives it the same protection as a manual entry.

The server schedules a background agent per user. An initial trigger to test is 50 new utterances or 10,000 new transcription characters. Each run reviews that user's entire available history of paired ASR and LLM texts and their current vocabulary. For large histories, analyze batches and combine the evidence. Count each occurrence once across repeated scans.

The agent proposes new terms, spelling variants, merges and removals. Require multiple independent observations. Give explicit spoken corrections more weight than LLM edits. An LLM rewrite alone cannot establish that ASR was wrong. Exclude passwords, verification codes and other sensitive values. Never change writing preferences or prompts.

For learned entries, track creation time, last use, total and recent frequency, useful corrections and confidence. A rare name that repeatedly needs correction can be more valuable than a frequent word that ASR consistently recognizes.

## Capacity policy

The self-hosted server enforces configurable per-user limits on every write, including manual edits. The following are proposed defaults.

| Limit | Default |
| --- | --- |
| Stored entries | 5,000 |
| Start compaction | Projected occupancy at or above 90% (4,500 entries) |
| Target after compaction | 75% (3,750 entries), including accepted additions where possible |
| Aliases per entry | 10 |
| Length of a term or alias | 100 characters |
| Total serialized size including aliases | Enforce a byte cap. Its default awaits measurement with multilingual dictionaries. |

Before each agent write, calculate the projected count and serialized size after deduplication and pending changes. Trigger compaction if either measure reaches its threshold. Apply the same percentages to the configured byte cap. The target leaves room for future additions. Hard limits always apply.

1. Merge exact duplicates and group spelling variants or known misrecognitions under one canonical term. Similar pronunciation alone is insufficient. Never exceed the alias limit.
2. Prune unused learned aliases, then rank learned entries for eviction. Prefer removing stale, infrequent, low-confidence entries and common words with little correction value.
3. Retain protected entries and admit the highest-value candidates that fit. If protection prevents reaching the target, preserve those entries and drop lower-value additions first. If protected entries fill capacity, pause automatic additions and prompt the user to manage the dictionary.
4. The server rejects any proposal that modifies a protected entry, reactivates a disabled or user-deleted term, or exceeds a hard limit. Remember user exclusions across history scans. A manual write that cannot fit must report the limit and preserve existing data.

## Publishing a revision

The agent proposes changes. The server validates them against the current revision, including any concurrent manual changes. Recompute a stale proposal before writing. Commit compaction and additions in one transaction, with one index reload per batch. Manual edits trigger a reload after saving.

Build a separate per-user index with `update_hotwords()`. Publish the new snapshot for ASR, matching and LLM hints only when the index is ready. Notify connected devices. Keep the previous snapshot active if the transaction or rebuild fails. Retry a pending rebuild without reapplying the batch. Active recordings retain their original snapshot until they finish.

## Acceptance examples

| Scenario | Expected result |
| --- | --- |
| ASR endpoint has no hotword support | No hint field is sent. Matching and LLM correction still run. |
| The dictionary holds 4,490 entries and a batch adds 10 distinct terms | Compaction runs before writing. With enough eligible entries, the final count falls to 3,750 or fewer. |
| Aliases push serialized size past the threshold first | Compaction runs even when entry count is low. |
| A user edits a term while the agent plans to remove it | The server preserves the manual edit and recomputes the proposal. |
| A recording spans a successful reload | All its stages use the original revision. The next recording uses the new one. |
