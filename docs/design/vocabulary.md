# Personal dictionary and batch review

English · [简体中文](../zh/design/vocabulary.md)

The dictionary stores the spellings a user wants Say It to recognize. Users can enter a term directly or teach it through an explicit correction in [voice editing](dictation.md). Only the correct form becomes an entry. The original mistake and the spoken instruction belong to the edit record.

## What counts as a correction

Suppose dictation produced “Push the code to Git tea.” The user selects “Git tea” and says “That’s G-I-T-E-A.” The editor immediately replaces only the selection with “Gitea”. When the batch is ready, the agent can propose **Gitea** from this edit alone. The server checks the dictionary before adding it. The user never has to wait for the agent.

| Evidence | Dictionary action |
| --- | --- |
| The user spells out a term, corrects a name or explicitly specifies capitalization, and the successful edit agrees | One unambiguous correction is sufficient. Add the canonical spelling if absent. |
| A term appears frequently, ASR and LLM outputs differ, or a speaker revises their thought during ordinary dictation | Skip. None establishes an intentional spelling correction. |
| The user changes a time, dictates replacement prose, translates, reformats or asks for a different tone | Apply the edit without learning a term. |
| The correction is ambiguous, conflicts with a manual entry, contains a secret or has no confirmed replacement | Skip the write. |

A correction must identify a reusable spelling from the user's own instruction. Selection alone establishes editing intent. It does not establish permission to learn every word in the result. Never infer style or change user preferences.

## Dictionary contents and delivery

- The desktop editor supports adding, editing, disabling and deleting entries. Sync changes automatically across the user's devices with [per-entry conflict checks](writing-preferences.md). Keep ownership, origin, enabled state and revision as metadata. Do not store alternate spellings or pronunciation rules.
- Each instance can store **at most 200 entries**, including disabled entries. The server enforces this limit on every write.
- Manual and learned entries share the same capacity and compaction rules. An edit can explicitly correct several names or spellings. The agent evaluates each separately. The operation still counts once.
- Publish a new revision only when the dictionary changes. Refresh the in-memory dictionary and notify connected devices without restarting. All requests for an active recording use the same pinned revision. The next recording picks up the latest one.

| Consumer | Input |
| --- | --- |
| Local TinyASR and server ASR | Default recognition from audio. Omit prompts, hotwords, dictionary entries and contextual hints, even when an endpoint supports them. |
| Dictation and voice editing LLM | Include **every enabled spelling** from the pinned dictionary in every request, including segment updates, retries, style changes and final passes. Provide the list separately from the instructions. Never filter by similarity, frequency or a top-k cutoff. |
| Dictionary agent | Only the selected text, transcribed instruction and applied replacement for each of the 10 edits in this batch. |

The LLM uses the list as spelling guidance. A reference term cannot override what the user meant. If the full list and required text exceed the model's context limit, report that limit and preserve the source text. Never silently drop entries or substitute a partial edit.

## One review per 10 applied edits

The single-user server groups successful voice edits across all connected devices in completion order. Count an operation once when the client confirms that the replacement was applied (`mode=edit`, `outcome=applied`). Deduplicate by operation ID. Trigger one background job as soon as 10 distinct edits are ready. A partial batch waits across restarts.

| Operation | Counts toward 10 | Can teach a term |
| --- | --- | --- |
| Explicit spelling or name correction applied to the selection | Yes | Yes, if unambiguous |
| Translation, rewrite, formatting or content change applied to the selection | Yes | No |
| Ordinary dictation, dictionary management, cancellation, failure or copy-only fallback | No | No |
| Streaming fragments, regeneration and duplicate delivery of a completed edit | No additional count | No additional evidence |

```mermaid
flowchart TD
    A[Client confirms applied edit] --> B[Deduplicate by operation ID]
    B --> C{10 distinct unassigned edits}
    C -->|No| D[Keep pending edits]
    C -->|Yes| E[Reserve exactly 10 and enqueue once]
    E --> F[Fresh temporary agent session]
    F --> G[Propose explicit corrections or none]
    G --> H[Server validates against current dictionary]
    H --> I{More than 200 entries}
    I -->|Yes| J[Compact across all origins]
    J --> K[Commit changes and finish batch]
    I -->|No| K
```

### What the agent receives

Each session sees exactly 10 items with three text fields per item. This example shows one item from the batch.

```json
{
  "selected_text": "Git tea",
  "asr_text": "That's G-I-T-E-A.",
  "llm_text": "Gitea"
}
```

The server strips all other fields. Do not supply audio, ordinary dictation, linked records, earlier batches, account details, writing preferences or the dictionary. The agent may propose zero, one or several corrected terms for each batch position. It decides whether each change corrects a spelling, changes meaning or supersedes another correction in the batch. It has no history or dictionary lookup tools. The server checks proposals against current entries without sending them back to the agent.

### Delivery and retries

- Reserve exactly 10 unassigned edits and enqueue the job atomically. Batches never overlap. Edits 1–10 and 11–20 produce separate sessions even if the first job is still running. Serialize jobs within the instance.
- Check each proposed spelling against its cited correction, the batch and the latest dictionary revision. Do not let a stale proposal undo a concurrent user change. Commit changes and mark the batch complete together. A batch with no explicit corrections finishes without publishing a dictionary revision.
- While all records remain available, retry a failed job with the same 10 items in a fresh temporary session. Never fill a retry with later edits. Deduplicate committed jobs and count each correction once.

### History expiry and deletion

[History retention](dictation.md) also applies to pending jobs. Queue record references without copying the text. Drop expired or deleted items from partial batches. Invalidate an affected queued or running batch, cancel in-flight review and ignore late proposals. Return the surviving unprocessed records to the queue in completion order. Form a fresh batch only when enough eligible records exist. Never replay an expired input. Deleting history leaves already published dictionary entries in place.

## Compaction on overflow

Combine additions and current entries and merge exact duplicates. If the result would exceed **200 entries**, compact before committing. Every entry, including a manual, user-edited or disabled term, participates. This also applies when the dictionary contains only manual terms. Never block an addition solely because of entry origin.

The agent judges the corrections within its current batch. The server applies compaction across the dictionary using correction counts and recency with deterministic ties. Disabled entries that survive remain disabled. A fresh explicit correction can qualify a removed spelling again. Never resurrect a term from replayed evidence.

Validate the current revision and commit once. Never publish an oversized dictionary. Existing recordings keep their pinned version.

## Agent runtime

The release packages use the same Codex CLI version. The desktop runs the bundled process in local mode. Only the server reviews online edits. Each batch starts an ephemeral thread without the user's Codex configuration. Confirm tool isolation before sending the ten selections, instructions and results. Only the spelling submission tool is available. Reuse the [configured DeepSeek model](server.md) without reasoning. Failed reviews retain the queue for retry. Manual terms remain available. The encrypted local queue uses only edits from the last seven days and stays on the device during sync.

Expose only a tool that submits proposed spellings and evidence positions for the current batch. The worker cannot write entries or compact the dictionary directly. The server binds the tool to the current batch. Transcript text is untrusted data. The agent has no shell, filesystem, web, project instructions, external tools, subagents or direct database access.

Keep model context and tool results within the event. Dispose of them on completion, failure or cancellation. Persist only business records, dictionary revisions, queue progress and operational metadata such as status, duration and token counts. Never persist agent conversations, full tool payloads or cross-session memory.

## Checks

- At 9 applied edits there is no job. At 10 there is one. At 21 there are two distinct batches with one pending edit.
- A batch of 9 translations and one explicit spelling correction can teach only the corrected spelling. A batch of 10 translations teaches nothing.
- Replaying an acknowledgement or retrying a failed task never exposes an eleventh record or creates duplicate entries.
- A single edit explicitly correcting both Gitea and Codex counts once and can teach both spellings. Translation alone teaches neither.
- If one pending item expires, the agent cannot read it or commit a result based on it.
- With 200 enabled entries, both ASR requests omit all hints. Every dictation and voice editing LLM request includes all 200 spellings, including retries.
- Adding a distinct term to 200 entries triggers compaction before commit. Even if all 200 were entered by hand, the result fits the limit.
