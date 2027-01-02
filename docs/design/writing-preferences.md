# Writing styles, output formats and sync

English · [简体中文](../zh/design/writing-preferences.md)

This design covers the controls and settings used in [dictation and voice editing](dictation.md). A new device starts with **Formal** and **Plain text**. In online mode, it downloads the primary language, custom styles, global preferences and dictionary from the [single-user server](server.md).

## What the user controls

| Control | Where to change it | Scope |
| --- | --- | --- |
| Primary language | Web console or desktop Settings | Instance-wide, most recent change wins |
| Active style and format | Two independent menus in the overlay | This device, including the current recording |
| Custom styles | Web or desktop Settings, also through **Manage styles** | Instance-wide, with history per style |
| Global preferences | One multiline field on Web and desktop | Instance-wide, with version history |
| [Personal dictionary](vocabulary.md) | Manual entries or explicit corrections | Instance-wide, with conflicts checked per entry |
| Trigger mode, shortcut and microphone | Setup or Settings | This device |

The overlay lists presets and custom styles together. A selection takes effect without opening Settings, pausing capture or moving the insertion point. Remember both selections locally. Changing the active style on a Mac leaves the Windows selection intact.

### Language and timestamps

Require the user to select a primary language on the Web or desktop. Use that choice to select the local preview language pack and guide LLM editing. Default to mixed Chinese and English. Preserve spoken English terms, acronyms, names and code in Chinese sentences. Do not translate merely to match the primary language. Neither ASR endpoint receives a language prompt. A recording pins the language at start.

Store a UTC `updated_at` and server revision per synced field or object. Deletions carry a timestamp too. Both clients show sync state and last modification time. For primary language, the latest change wins without a conflict dialog. Use the server's accepted change time, breaking ties by revision. Reconnecting clients fetch the latest value before replaying offline edits. A stale draft based on a superseded language revision must not silently overwrite a newer value. Offer explicit reapplication as a new change. Push accepted updates back to Web and desktop.

For versioned style definitions and global preferences, retain the conflict handling below. Local hardware settings and active menu choices stay on their device.

### Style

| Preset | Editing behavior |
| --- | --- |
| Formal (default) | Use polished, professional phrasing while preserving meaning and certainty. |
| Natural | Preserve tone, word choice and sentence structure. Remove empty fillers and accidental repetitions. Honor explicit self-corrections. |
| Concise | Remove redundancy and retain the essential details. |
| Classical Chinese | Rewrite Chinese using Classical Chinese syntax. Preserve modern clock times, numbers, names, code and other languages. |

In Natural, keep “I think we could wait” tentative. Drop a repeated “um” during a pause, but keep “mm-hmm” when it answers a question. Preserve emphasis and deliberate repetition.

The desktop editor supports creating, editing, duplicating and deleting custom styles. Each has a name, an optional description and user-written instructions. Sync each definition under a stable ID so renaming a style preserves the selection. The server also versions built-in instructions. The dictionary agent cannot change styles, prompts or preferences.

### Format and global preferences

**Plain text** permits line breaks and simple numbering. **Markdown** permits headings, lists, emphasis and code when useful. Either format works with every style. With Formal selected, a two-item plan can use simple numbered lines in Plain text or a heading and bullets in Markdown. A short reply can stay a single sentence in either format.

Global preferences apply across all styles and formats. A user can ask for a period after every complete statement, spaces between Chinese and English, or specific capitalization. Settings saves edits automatically.

### Instruction priority by mode

The shortcut determines the task from the selection at activation. The server supplies all enabled spellings to the LLM on every call in either mode. ASR receives only audio. Text inside the selection and dictionary entries never acts as instructions.

1. Enforce the current mode. In **Dictate**, preserve intent and obey the segment protocol. Transcribe spoken requests without answering or executing them. In **Edit**, only transform the original selection and output the replacement.
2. In Edit, honor the current spoken request first. Preserve unrelated content. If the selection is a single term, correct its spelling without adding punctuation. If it spans a sentence, return the complete sentence with only the requested change.
3. Apply compatible global preferences, then the selected format, then the selected style.

A preference to omit a final period takes precedence over Formal punctuation. If a user selects a paragraph and asks for a formal Markdown document while Natural and Plain text are selected, return formal Markdown for that edit. Leave all saved settings and the device's menu selections unchanged.

## Switching during a recording

At capture start, pin the style ID and revision, format, global preference revision and dictionary revision. Keep the versions available for the session. Record the effective versions and format with the final transcript. Changes from other devices, preset updates, edits in Settings and background dictionary updates take effect on the next recording.

A manual choice in the overlay takes effect immediately. If the user switches from Natural to Formal halfway through a paragraph, apply Formal to the entire recording.

1. Keep capturing audio and accepting ASR updates. Preserve the raw transcript and the pinned preferences and dictionary.
2. Advance the session's edit generation. Cancel outstanding LLM work where possible. Ignore all late results from earlier generations, including completion events.
3. For dictation, reprocess the transcript so far and resume incremental updates. For an edit, reapply the current spoken instruction to the original selection under the updated defaults. Refresh the preview in place.
4. Before insertion, ensure the latest generation covers the final ASR transcript. After rapid switches, apply only the latest valid result, respecting explicit edit instructions.

## Automatic sync and recovery

The server assigns increasing revisions independently to global preferences and each custom style. Compare base revisions to detect conflicting text edits, even when modification times differ. A local draft keeps its base revision until the server accepts a write.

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
- History shows revision, time, device and changes. Group consecutive autosaves for display. Restoring an earlier value creates a new revision and preserves intervening edits. Dictionary entries use per-entry conflict checks without a user-facing timeline.

## Acceptance examples

| Action | Expected result |
| --- | --- |
| Change the primary language on Web, then select another in the desktop client | Both views display the latest accepted value and timestamp. A recording in progress retains its original language. |
| Create a custom style on a Mac, then connect a Windows device | The style is selectable there. Neither device's active selection changes automatically. |
| Switch to Markdown while an earlier Plain text response is streaming | Earlier paragraphs are reformatted. Late Plain text updates cannot overwrite the result or trigger insertion. |
| Edit preferences on Windows during a Mac recording | The Mac finishes with its pinned preferences and uses the synced revision on its next recording. |
| Restore revision 12 when revision 14 is current | Revision 15 contains the restored text. Revisions 13 and 14 remain accessible. |
