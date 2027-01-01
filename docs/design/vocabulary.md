# Personal dictionary and full agent review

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
- Each user can store **at most 200 entries**, including disabled entries. The server enforces this limit on every write.
- Manual entries and user edits are protected. Keep disabled entries disabled and respect explicit deletions until the user restores them. Never overwrite a conflicting manual spelling.
- Publish a new revision only when the dictionary changes. Refresh the in-memory dictionary and notify connected devices without restarting. All requests for an active recording use the same pinned revision. The next recording picks up the latest one.

| Consumer | Input |
| --- | --- |
| Local TinyASR and server ASR | Default recognition from audio. Omit prompts, hotwords, dictionary entries and contextual hints, even when an endpoint supports them. |
| Dictation and voice editing LLM | Include **every enabled spelling** from the pinned dictionary in every request, including segment updates, retries, style changes and final passes. Provide the list separately from the instructions. Never filter by similarity, frequency or a top-k cutoff. |
| Dictionary agent | The complete current dictionary and all of this user's available correction records, including linked exchanges. |

The LLM uses the list as spelling guidance. A reference term cannot override what the user meant. If the full list and required text exceed the model's context limit, report that limit and preserve the source text. Never silently drop entries or substitute a partial edit.

## Full review in a temporary session

The self-hosted server schedules a background review after a proposed **10,000 new ASR characters** per user. Count each finalized recording once. Partial results, retries, reformatting and LLM output do not count. This counter determines when to run. Every run reviews the same scope regardless of the last run's date.

```mermaid
flowchart TD
    A[Scheduled review] --> B[New temporary agent session]
    B --> C[Read the entire dictionary and correction history]
    C --> D[Validate evidence and deduplicate spellings]
    D --> E{More than 200 entries}
    F[Manual addition] --> E
    E -->|Yes| G[Compact eligible learned entries]
    E -->|No| H[Check ownership and revision]
    G --> H
    H --> I[Commit at most 200 entries atomically]
```

1. Serialize reviews per user and coalesce pending triggers. Each run reads the complete dictionary and all available correction exchanges. Include the selected text, spoken instruction, replacement, application outcome and reliably linked source records. If necessary, read the history in pages within the same session and combine the evidence across all pages.
2. Check every proposed addition against an explicit correction. Count each distinct correction once, even across repeated reviews. Ordinary dictation and unrelated conversations cannot supply learning evidence. Do not retain a history cursor between runs.
3. Combine protected entries, existing learned entries and eligible new spellings. Check the resulting size after deduplication. If it exceeds the cap, compact before writing.
4. The server verifies ownership, supporting records, protected entries, exclusions, capacity and the current revision. Recompute against fresh state after a concurrent edit. Commit all changes atomically. A failure leaves the published dictionary intact. A retry starts a fresh session and performs the full review again.

## Compaction on overflow

Apply the same limit to manual additions and agent proposals. Keep all manual, user-edited and disabled entries. Reserve space for an explicit manual addition ahead of automatically learned terms. Merge exact duplicates, then keep learned spellings with the strongest correction evidence. Prefer more independent corrections, then the most recent correction. Break ties consistently so repeated reviews with unchanged evidence cannot rotate entries.

Never persist more than 200 entries, even briefly. If protected entries already fill the dictionary, skip automatic additions. For a manual addition, explain that the user must free a slot. Do not change the active recording's dictionary or delete correction history to make space.

## Agent runtime

Reuse the Codex CLI core and its agent loop in a stripped-down server worker. The worker may stay resident. Each event starts a fresh ephemeral session with a non-thinking model and tool calling. The agent model can share the editing model configuration when compatible or use a separate configuration.

Expose only tools scoped to the event owner for reviewing correction history, following links, inspecting the dictionary and proposing additions or compaction. The server binds the user identity. Transcript text is untrusted data. The agent has no shell, filesystem, web, project instructions, external tools, subagents or direct database access.

Keep model context and tool results within the event. Dispose of them on completion, failure or cancellation. Persist only business records, dictionary revisions, queue progress and operational metadata such as status, duration and token counts. Never persist agent conversations, full tool payloads or cross-session memory.

## Checks

- A later review considers an earlier explicit correction alongside recent ones. Replaying an unchanged history produces neither duplicate entries nor a new revision.
- A user deletion during a review takes precedence. Translations and style changes alone cannot teach a term.
- With 200 enabled entries, both ASR requests omit all hints. Every dictation and voice editing LLM request includes all 200 spellings, including retries.
- Adding a distinct term to 200 entries triggers compaction before commit. If all 200 are protected, none is removed.
