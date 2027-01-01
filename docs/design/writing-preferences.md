# Writing styles, output formats and sync

English · [简体中文](../zh/design/writing-preferences.md)

This design covers the controls and settings used in a [dictation session](dictation.md). A new device starts with **Natural** and **Plain text**. It downloads the user's custom styles, global preferences and vocabulary from the self-hosted server.

## What the user controls

| Control | Where to change it | Scope |
| --- | --- | --- |
| Active style and format | Two independent menus in the overlay | This device, including the current recording |
| Custom styles | Settings, also accessible through **Manage styles** | Account, with history per style |
| Global preferences | One multiline field in Settings | Account, with version history |
| [Personal vocabulary](vocabulary.md) | Vocabulary editor or background learning | Account, with conflicts checked per entry |
| Trigger mode, shortcut and microphone | Setup or Settings | This device |

The overlay lists presets and custom styles together. A selection takes effect without opening Settings, pausing capture or moving the insertion point. Remember both selections locally. Changing the active style on a Mac leaves the Windows selection intact.

### Style

| Preset | Editing behavior |
| --- | --- |
| Natural (default) | Preserve tone, word choice and sentence structure. Remove empty fillers and accidental repetitions. Honor explicit self-corrections. |
| Formal | Use polished, professional phrasing while preserving meaning and certainty. |
| Concise | Remove redundancy and retain the essential details. |
| Structured | Organize related ideas into paragraphs or lists without adding claims. |

In Natural, keep “I think we could wait” tentative. Drop a repeated “um” during a pause, but keep “mm-hmm” when it answers a question. Preserve emphasis and deliberate repetition.

The desktop editor supports creating, editing, duplicating and deleting custom styles. Each has a name, an optional description and user-written instructions. Sync each definition under a stable ID so renaming a style preserves the selection. The server also versions built-in instructions. The vocabulary agent cannot change styles, prompts or preferences.

### Format and global preferences

**Plain text** permits line breaks and simple numbering. **Markdown** permits headings, lists, emphasis and code when useful. Either format works with every style. With Structured selected, a two-item plan can use simple numbered lines in Plain text or a heading and bullets in Markdown. A short reply can stay a single sentence in either format.

Global preferences apply across all styles and formats. A user can ask for a period after every complete statement, spaces between Chinese and English, or specific capitalization. Settings saves edits automatically.

Resolve conflicting instructions in descending priority.

1. Preserve intent, treat speech as dictation and obey the segment update protocol. Never answer or execute spoken instructions.
2. Apply explicit global preferences.
3. Apply the selected output format.
4. Apply the selected style.

For example, a preference to omit a final period takes precedence over Formal punctuation. Vocabulary candidates and the transcript supply context. They cannot override these instructions.

## Switching during a recording

At capture start, pin the style ID and revision, format, global preference revision and vocabulary revision. Keep the versions available for the session. Record the effective versions and format with the final transcript. Changes from other devices, preset updates, edits in Settings and background vocabulary updates take effect on the next recording.

An explicit overlay selection is the exception. If the user switches from Natural to Formal halfway through a paragraph, apply Formal to the entire recording.

1. Keep capturing audio and accepting ASR updates. Preserve the raw transcript and the pinned preferences and vocabulary.
2. Advance the session's edit generation. Cancel outstanding LLM work where possible. Ignore all late results from earlier generations, including completion events.
3. Reprocess the full transcript available so far with the new selection. Replace the previous rendering in place, then resume incremental editing for newly recognized speech.
4. Before insertion, ensure the latest generation covers the final ASR transcript. Rapid switches must yield one result in the last selected style and format.

## Automatic sync and recovery

The server assigns increasing revisions independently to the global preferences and each custom style. Clients compare revisions, never device clocks. A local draft keeps its base revision until the server accepts a write.

```mermaid
sequenceDiagram
    participant M as Mac
    participant S as Server
    participant W as Windows
    M->>S: Save preferences based on revision 12
    S-->>M: Accepted as revision 13
    Note over W: Offline draft based on revision 12
    W->>S: Reconnect and submit draft based on 12
    S-->>W: Conflict with revision 13
    Note over W: Compare both versions and merge
    W->>S: Save merged text based on 13
    S-->>W: Accepted as revision 14
    S-->>M: Notify revision 14
```

- Save the draft locally on edit. After about one second of inactivity, send the change and its base revision. Show pending, synced, offline or conflict status. Keep newer edits if a previous save finishes while the user is typing.
- Accept a write only if its base matches the current revision. Notify other online clients after saving. On reconnect, fetch changes and retry pending drafts. A device with no local edits silently adopts the server copy.
- On conflict, preserve both texts. Offer the server version, the local draft or a manual merge with a side-by-side comparison. Resubmit the user's choice against the latest revision. A further concurrent edit requires another check.
- History shows revision, time, device and changes. Group consecutive autosaves for display. Restoring an earlier value creates a new revision and preserves intervening edits. Vocabulary entries use per-entry conflict checks without a user-facing timeline.

## Acceptance examples

| Action | Expected result |
| --- | --- |
| Create a custom style on a Mac, then connect a Windows device | The style is selectable there. Neither device's active selection changes automatically. |
| Switch to Markdown while an earlier Plain text response is streaming | Earlier paragraphs are reformatted. Late Plain text updates cannot overwrite the result or trigger insertion. |
| Edit preferences on Windows during a Mac recording | The Mac finishes with its pinned preferences and uses the synced revision on its next recording. |
| Restore revision 12 when revision 14 is current | Revision 15 contains the restored text. Revisions 13 and 14 remain accessible. |
