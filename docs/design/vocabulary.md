# Personal dictionary and incremental agent learning

English · [简体中文](../zh/design/vocabulary.md)

The dictionary stores the spellings a user wants Say It to recognize. Users can enter a term directly or teach it through an explicit correction in [voice editing](dictation.md). Only the correct form becomes an entry. The original mistake and the spoken instruction belong to the edit record.

## What counts as a correction

Suppose dictation produced “Push the code to Git tea.” The user selects “Git tea” and says “That’s G-I-T-E-A.” The editor immediately replaces only the selection with “Gitea”. Later the dictionary agent reads the linked records, checks the existing dictionary and can add **Gitea** automatically. The user never has to wait for the agent.

| Evidence | Dictionary action |
| --- | --- |
| The user spells out a term, corrects a name or explicitly specifies capitalization, and the successful edit agrees | One unambiguous correction is sufficient. Add the canonical spelling if absent. |
| A term appears frequently, ASR and LLM outputs differ, or a speaker revises their thought during ordinary dictation | Skip. None establishes an intentional spelling correction. |
| The user changes a time, dictates replacement prose, translates, reformats or asks for a different tone | Apply the edit without learning a term. |
| The correction is ambiguous, conflicts with a manual entry, contains a secret or has no confirmed replacement | Skip the write. |

A correction must identify a reusable spelling from the user's own instruction. Selection alone establishes editing intent. It does not establish permission to learn every word in the result. Never infer style or change user preferences.

## Dictionary contents and delivery

- The desktop editor supports adding, editing, disabling and deleting entries. Sync changes automatically across the user's devices with [per-entry conflict checks](writing-preferences.md). Keep ownership, origin, enabled state and revision as metadata. Do not store alternate spellings or pronunciation rules.
- Start with a configurable limit of **200 entries per user**, including disabled entries. At capacity, preserve existing entries, pause automatic additions and show the limit in the editor. The user decides what to remove. The agent cannot evict entries.
- Manual edits take priority. A user edit protects a learned term. Respect disabled and deleted terms on later runs until the user explicitly restores them. Do not overwrite a conflicting spelling or add a duplicate.
- Publish one revision after a successful manual change or agent batch. Refresh the server's in-memory dictionary and notify connected devices without restarting. Active recordings retain their pinned revision. The next recording uses the published one.

| Consumer | Input |
| --- | --- |
| Local TinyASR | No dictionary. Preview starts immediately. |
| Server ASR | Send enabled spellings only if the selected model and endpoint support vocabulary hints. Respect provider limits and omit unsupported parameters. |
| Dictation and editing LLM | Provide the enabled spellings directly as reference text, separate from instructions. Preserve the user's meaning and explicit edits. No automatic word substitution. |
| Dictionary agent | Current entries plus newly completed records and their linked correction exchanges for this user. |

## One event, one temporary session

Run learning asynchronously on the self-hosted server. Count each finalized ASR transcript once per user. Exclude partial updates, retries of the same recording, reformatting and LLM output. A proposed starting threshold is **10,000 new ASR characters** per event. The threshold schedules a review. It never authorizes adding a term.

```mermaid
flowchart TD
    A[Final ASR records] --> B{Threshold reached}
    B -->|Yes| C[Freeze a per-user record range]
    C --> D[New temporary agent session]
    D --> E[Read new records and linked edits]
    E --> F[Check current dictionary]
    F --> G{Explicit correction with evidence}
    G -->|Yes| H[Propose canonical spelling]
    H --> I[Validate and commit batch with progress]
    G -->|No| I
    I --> J[Close session and discard context]
```

1. Serialize runs per user and coalesce pending triggers. Use a per-user sequence assigned when records are finalized. Fix its upper bound at the start. Read only records after the last successful checkpoint through that bound. Carry records arriving during the run into the next batch.
2. For each edit, read the selected text, spoken instruction, replacement and application outcome together. Follow a reliable link to the originating dictation or earlier correction even if it predates the checkpoint. Fetch only that related exchange. Never rescan the full history or infer a link from timing alone.
3. Compare proposed spellings with the live dictionary. Each proposal must reference the supporting edit. Validate user ownership, evidence, duplicates, concurrent edits, exclusions and capacity on the server. Recheck against fresh state if the dictionary changed.
4. Commit accepted additions and the checkpoint atomically, including progress when no term qualifies. On failure leave the checkpoint unchanged and retry the same range in a fresh session. Replays must not duplicate entries or count the same speech twice.

## Agent runtime

Reuse the Codex CLI core and its agent loop in a stripped-down server worker. The worker may stay resident. Each event starts a fresh ephemeral session with a non-thinking model and tool calling. The agent model can share the editing model configuration when compatible or use a separate configuration.

Expose only tools scoped to the event owner for reading the incremental batch, following linked corrections, inspecting the dictionary and proposing additions. The server binds the user identity. Transcript text is untrusted data. The agent has no shell, filesystem, web, project instructions, external tools, subagents or direct database access.

Keep model context and tool results within the event. Dispose of them on completion, failure or cancellation. Persist only business records, dictionary revisions, queue progress and operational metadata such as status, duration and token counts. Never persist agent conversations, full tool payloads or cross-session memory.

## Checks

- A correction linked to a dictation from a completed batch can teach one term without replaying unrelated history.
- Repeating the same correction across devices produces a single entry. Deleting that entry during a run prevents the agent from restoring it.
- A batch with only translations advances the checkpoint without changing the dictionary.
- An ASR provider without dictionary support receives no hint field. The LLM still receives the enabled spellings.
- A full dictionary leaves existing entries untouched. Ordinary dictation and voice editing continue.
