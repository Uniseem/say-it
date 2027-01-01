# Desktop dictation and transcription

English · [简体中文](../zh/design/dictation.md)

Say It is an open-source, self-hosted dictation project for macOS and Windows. This document describes intended behavior. The desktop client captures speech and previews text. The self-hosted server coordinates two independently configurable stages, automatic speech recognition (ASR) and language model (LLM) editing. Operators can use self-hosted models or configured external providers. Say It requires no vendor-operated account or subscription.

## From shortcut to insertion

First-run setup explains microphone access and the permissions needed for global shortcuts and insertion. Let the user choose a trigger mode, demonstrate it, capture a binding, flag detectable conflicts and run a trial through insertion.

| Mode | Single key | Two-key chord |
| --- | --- | --- |
| Hold | Press to record, release to submit | Hold the first key, press and hold the second, then release the second to submit |
| Toggle | Tap to start, tap again to submit | Hold the first key and tap the second to start. Repeat the chord to submit |

Reject standalone letters, digits and common modifiers such as Shift. Offer only supported single keys on each platform. Start capture on the activation event, even if the network connection is pending. Escape during capture or processing cancels the session, stops retries, discards temporary buffers and prevents late results from reaching the input field.

Center the overlay slightly above the bottom of the active display's usable area, clear of the Dock or taskbar. Keep its bottom edge fixed. Show a level indicator and elapsed time. Grow upward to three or four lines, fade older text at the top and follow new speech. Expand to review the full transcript. Manual scrolling pauses following until the user returns to the latest text. Neither expansion nor the [style and format menus](writing-preferences.md) take input focus.

One passage can change twice. [TinyASR](https://github.com/dkaraush/tinyasr) displays tentative local text. Server ASR corrects the same span. LLM editing refines it again. Increase contrast as the text settles and animate only changed spans. Coalesce rapid updates and skip unchanged transitions. Never delay insertion for animation.

### Input focus and result display

Recording can start without a text field. When the user releases the key or toggles recording off, identify the editable control with keyboard focus. The mouse pointer can be anywhere. Keep only a temporary local reference to verify focus without reading the field.

| Scenario | When the final text is ready |
| --- | --- |
| A field has focus throughout, or the user selects one during recording | Verify that the field identified at stop still has focus and insert once. |
| The user moves from field A to B while recording | Target B. Insert there if it retains focus. |
| No field has focus at stop, or focus changes while waiting | Show the result in the same overlay. Clicking a field later never triggers automatic insertion. |
| The target is uncertain, insertion fails or success is unclear | Offer to copy the result. Never retry blindly and risk duplicate input. |

Keep the final text visible and indicate whether there was no input field, focus changed or insertion could not be confirmed. Only **Copy** writes the displayed result to the clipboard. **Close** or Escape dismisses the result and keeps completed text history. An optional **Paste last dictation** shortcut inserts only on explicit activation into the field focused at that time.

## Streaming and recovery

```mermaid
flowchart LR
    A[Microphone] --> B[Memory buffer]
    B --> C[TinyASR]
    C --> D[Overlay]
    B --> E[Upload queue]
    E --> F[Server ASR]
    F --> D
    F --> G[Raw transcript]
    G --> H[Hotword candidates]
    H --> I[LLM editing]
    I --> D
    I --> J[Final text]
    J --> K{Field selected at stop still focused}
    K -->|Yes| L[Attempt insertion once]
    K -->|No| M[Show result with Copy]
    L -->|Failed or uncertain| M
```

Start local preview and upload in parallel with capture. Forward ASR and LLM deltas to the overlay as they arrive whenever the endpoint supports streaming. Batch-only endpoints return completed segments while other stages continue. Keep transmission, recognition and editing boundaries independent.

- **Transport.** Upload from the start. Number chunks within a session. The server deduplicates retries and acknowledges the highest contiguous sequence received. An acknowledgement confirms receipt, not transcription. Retain enough audio in memory to replay unfinished recognition.
- **Recognition.** Stream when the provider supports it. For file-only APIs, assemble bounded segments in memory. Prefer speech pauses near provider duration or size limits. If a hard cut is unavoidable, overlap briefly and reconcile the shared words. Order results by source segment, even when responses arrive out of order.
- **Editing.** Send a stable, complete thought to the LLM as soon as it is available. There is no minimum recording duration. Prefer semantic boundaries, then pauses, then a length limit. Timers only regulate request frequency and maximum wait. A pause can close a segment without ending the recording. Flush any remaining text at stop.

| Failure | User-visible outcome and recovery |
| --- | --- |
| Network interruption | Local preview continues. Reconnect automatically and resend missing chunks. If recognition state is lost, replay the unfinished segment from memory through a new stream or bounded batch request. Respect provider pacing limits. |
| Recording ends offline | Show pending status. Offer to wait, retry, use the local preview or cancel. Accepting the preview prevents later automatic insertion. |
| ASR fails | Retry unfinished recognition while audio is available. Never silently omit missing speech. |
| LLM fails | Keep the ASR text available for retry or explicit insertion. Do not present a partial edit as final. |
| Memory limit or process exit | Warn before a buffer fills and offer to finish or use the preview. A process exit loses unprocessed audio. Never spill audio to disk. |

## Full context, incremental edits

Give each speech segment a stable ID and track revisions when ASR changes the text. Every LLM request includes the entire session transcript so far, prior edited segments, the explicit range to edit and the [active writing settings](writing-preferences.md). Mark unfinished speech as context only. Supply relevant vocabulary candidates separately from the untouched ASR text.

For example, if segments 1 and 2 have been edited, 3 is stable and 4 is still forming, send all four and request edits to 3 only. Stream changes by segment ID. An independently applicable operation can cover a short phrase. Preview it as soon as the operation is complete, without waiting for the sentence or request to finish.

| Operation | Meaning |
| --- | --- |
| `append` | Add edited text for a newly completed segment. Replaying a result must not duplicate the segment. |
| `replace` | Revise an existing segment in place. An explicit later correction can target an earlier segment outside the requested range. |

If “meet at three” is followed by “actually, four”, revise the earlier time and suppress the correction phrase. Preserve the original ASR text. Discard results based on superseded transcript revisions or style selections. At stop, finalize ASR, edit the remaining range and check the entire result for corrections, repeated boundaries and consistent formatting. Return only required changes. Wait for complete coverage before insertion.

Model context limits need an explicit overflow policy. Never silently discard earlier speech or present a truncated result as complete.

### Streaming replacements in the overlay

Keep separate local, ASR and edited text per segment. Track its ID, ASR revision and edit generation. A sentence under LLM revision can coexist with an ASR correction and live local text further down. Only the final result reaches the target application.

- Align stable surrounding text and compare phrases. Replace only the confirmed span and leave the unprocessed suffix visible. Deletions and reordering can shift character offsets. Buffer only spans whose alignment remains ambiguous.
- For “so our project mainly supports macOS and Windows”, replace “so our project” with “Our project” while the rest stays visible. Never clear the sentence and replay it character by character.
- Ignore late local previews and obsolete ASR results. A genuine ASR revision invalidates only affected edits. Reprocess those against the revised source. A [style or format switch](writing-preferences.md) reprocesses the full transcript with the same in-place transitions.
- Coalesce bursts within a frame. Resume transitions from the visible state, keep unchanged text and scroll position stable and minimize line reflow. Skip intermediate animations when updates arrive quickly. Never queue animations or delay insertion.

## Privacy and text history

Only the current dictation, personal vocabulary and user-configured writing instructions supply context for live editing. Do not collect application identity, window titles, surrounding or selected text, screenshots, clipboard contents or unrelated keystrokes. Use system access only for capture, shortcut handling, overlay placement and safe insertion.

- **Memory only.** Keep audio, upload retries and local previews out of persistent storage on client and server, including temporary files, request logs and durable queues. Release audio as recognition completes or the session is discarded. External providers receive the data needed for their stage. Their retention policies are separate from Say It's.
- **Text history.** Associate each completed server transcription with the user, session, time and duration. Keep the raw ASR output before vocabulary correction and the final LLM output with its effective settings. If editing fails, distinguish a missing result from a completed edit. Background learning reads text only.

[Personal vocabulary and automatic compaction](vocabulary.md) covers optional ASR hints, phonetic matching, LLM candidates, background learning and index reloads. When ASR lacks hint support, omit the parameter and continue downstream correction.

## Initial values to test

These are tuning candidates, not measured performance or hard limits.

| Area | Starting point |
| --- | --- |
| Overlay | 64–96 logical pixels above the usable bottom edge, 150–200 ms height changes |
| Audio | 40–100 ms transport chunks |
| Rendering | Target 60 FPS or higher, coalesce bursts over 16–50 ms |
| Text transitions | Fade in additions over 60–100 ms, replace or close gaps over 100–150 ms |
| Latency targets | Overlay under 100 ms, first local text under 500 ms, stop to insertion under 1.5 seconds for short input and about 2 seconds for longer input |

Validate on both platforms with mixed-language speech, mid-word cuts, reconnects, out-of-order responses, changed focus and a vocabulary reload during capture. Check for missing or duplicated text, stale insertions and persisted audio.
