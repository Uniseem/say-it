# Single-user server and model setup

English  [简体中文](../zh/design/server.md)

One self-hosted instance serves one person across their Mac and Windows devices. The Web console and desktop clients share the same password, settings, dictionary and history. There are no usernames, registration, team roles or separate administrator accounts.

## First connection

1. Set the initial password before listening. Compose requires a password. On the CLI, prompt on first start or accept `-password`. Preserve the saved password on restart and reject remote initialization.
2. In the Web console, configure Alibaba Cloud Model Studio for Qwen-Audio-4 speech recognition and enter the DeepSeek configuration. Both are required. The setup page shows connection and capability checks for each.
3. The desktop sign-in form asks only for the server address and password. Select the primary language in the Web console or during desktop onboarding, then choose the microphone and shortcut and try [dictation](dictation.md).

Choose **Local mode** or **Online service** at first launch. Local mode needs just two keys, one for Alibaba Cloud Model Studio and one for DeepSeek. macOS stores the profile in Keychain. Windows encrypts it with current-user DPAPI. Local mode resumes on launch without a Say It server. Online service uses an address and password for sync and text history. Both modes need Internet access. The desktop sends audio directly to Model Studio and transcripts and selections directly to DeepSeek.

Model Studio requires a key and both model IDs. The defaults are `qwen-audio-4-asr-streaming` and `qwen-audio-4-asr`. Local advanced settings and the Web console accept custom ASR model names and separate streaming and file URLs, plus a DeepSeek model name and API base. Empty ASR URLs use the region and workspace. Custom endpoints must implement the respective protocols. Reenter credentials when changing their destinations.

Desktop sessions fetch persistent credentials through `/api/device`. macOS uses Keychain and Windows uses current-user DPAPI. Each configured server key replaces its local key and endpoint together. A missing server key inherits the local configuration. Connect only to trusted instances over HTTPS on public networks. Session revocation leaves downloaded keys intact. Rotate them at the provider when needed.

On connection, merge pending local terms by exact spelling, preserving server settings on duplicates. Above 200 entries the server starts an isolated Codex session to select removals. Validate the selection, session and revision before committing the merge atomically. A failed merge leaves both profiles available for retry.

### Address handling

Trim whitespace, normalize a full-width colon between host and port, and parse the address as a URL. Preserve explicit ports and reverse proxy path prefixes. Remove trailing slashes before joining API paths. Use the corresponding WebSocket scheme for each connection.

| User input | Resolved base |
| --- | --- |
| `https://say.example.org/` | `https://say.example.org` |
| `https://say.example.org:8443/voice/` | `https://say.example.org:8443/voice` |
| `http://192.168.1.20:8080/` | `http://192.168.1.20:8080` |
| `say.example.org:9443` | Try HTTPS with port 9443 |
| `192.168.1.20：8080` | Try HTTPS with port 8080, offer HTTP explicitly if needed |
| `https://[2001:db8::1]:8443/` | `https://[2001:db8::1]:8443` |

For a missing scheme, probe HTTPS without credentials. Explicit HTTP is supported. Show the resolved address and warn before sending a password or text over plaintext HTTP. Never silently downgrade or ignore a certificate failure. Recommend HTTPS on untrusted networks because [TLS protects credentials and session data in transit](https://cheatsheetseries.owasp.org/cheatsheets/REST_Security_Cheat_Sheet.html). Reject embedded credentials, unsupported schemes, invalid ports and ambiguous paths with an actionable error.

## Web console

| Page | Controls |
| --- | --- |
| Models | One Model Studio ASR connection for both Qwen-Audio-4 endpoints, plus the LLM endpoint and model ID. Set credentials, region and workspace as applicable. Test both recognition paths and save. |
| Language and writing | Required primary language, custom styles and global preferences with [two-way sync](writing-preferences.md) |
| Personal dictionary | Manage entries and see the [200-entry limit](vocabulary.md) |
| History | Search, filter, compare, copy, reprocess, export and delete retained text |
| Instance | Change password, revoke device sessions and set text retention |

Expose exactly two model configurations. TinyASR is bundled with the desktop preview path. The ASR slot receives audio and transport parameters only. The LLM slot handles dictation, selection edits and the dictionary agent in non-thinking mode. Check streaming, cancellation and tool support independently. Report missing tool support for background learning without blocking ordinary input. The desktop uses the two configured Model Studio paths. Never switch providers or editor models automatically. Local TinyASR remains available for preview and manual insertion.

## Alibaba Cloud Model Studio integration

On 2026-12-30, [Alibaba Cloud's release list](https://help.aliyun.com/zh/model-studio/newly-released-models) included both Qwen-Audio-4 ASR variants. Use the streaming endpoint by default for dictation and selection edits. Automatically use the file endpoint only for recovery after capture stops.

| Model | Input and output | Fit |
| --- | --- | --- |
| [`qwen-audio-4-asr-streaming`](https://help.aliyun.com/zh/model-studio/real-time-speech-recognition-user-guide) | WebSocket binary audio in, revisable intermediate text and final sentences out. The duration column gives no numeric maximum. | Primary path for the entire 5-minute session. |
| [`qwen-audio-4-asr`](https://help.aliyun.com/zh/model-studio/non-realtime-speech-recognition-user-guide) | One complete recording up to 5 minutes. URL input supports files up to 2 GB. Base64 requests must fit 10 MB. Optional SSE streams text after the upload. | Recovery from the complete recording held in desktop memory. Never persist audio or publish a recording URL. |

A 5-minute recording of mono 16 kHz, 16-bit PCM occupies 9,600,000 bytes. Base64 expands it to 12,800,000 bytes before JSON overhead. For file mode, compress in memory or split at pauses below both limits. Do not assume the full duration fits a single Base64 request.

### Streaming adapter

1. Open the [WebSocket connection](https://help.aliyun.com/zh/model-studio/qwen-audio-asr-streaming-websocket-api), send `run-task` and wait for `task-started`. Buffer early audio in memory. Send mono PCM at 16 kHz in binary frames. Start testing with 100 ms frames.
2. Keep [automatic language recognition](https://help.aliyun.com/zh/model-studio/qwen-audio-asr-streaming-client-events). Chinese and English support intermediate results. Omit language hints, vocabulary, context and built-in polishing. Only the editing LLM applies the dictionary and writing instructions.
3. Map [server events](https://help.aliyun.com/zh/model-studio/qwen-audio-asr-streaming-server-events) by task ID and `sentence_id`. Ignore heartbeat frames. Replace the provisional span with `payload.output.sentence.text`. On `sentence_end=true`, finalize that sentence and allow LLM work to proceed while recording continues.
4. For a normal stop, send `finish-task`, drain remaining results and wait for `task-finished`. For [manual local insertion](dictation.md), abort the stream and LLM work immediately. Closing the socket does not confirm that the external service stopped computing.
5. On a broken stream, [discard the failed connection](https://help.aliyun.com/zh/model-studio/speech-recognition-best-practices). Let local capture continue. If a complete streaming result cannot be confirmed, use the file recovery path below.

### Whole-recording recovery

The desktop retains the current PCM recording in memory through ASR confirmation. Recovery also goes directly to Model Studio.

1. Absorb short jitter in the ordered upload queue while the task remains healthy. A failed handshake, broken connection, unresolved audio gap or missing final acknowledgement marks the stream incomplete. Silence alone is not a failure. Continue capture and TinyASR preview. Stop the failed ASR task, invalidate its LLM work and show the recovery state.
2. After capture stops, recover the entire recording if the stream was incomplete. Serialize attempts and abandon recovery on cancellation.
3. Recover recordings up to 50 seconds in one request. For longer input, aim for parts of at most 50 seconds, cutting near pauses. This is a tuning choice based on the repeated-speech test. Encode FLAC in memory. The desktop sends a Base64 audio data URI to the file endpoint and checks the **serialized request size** before each call. If too large, split near a pause, re-encode and check each part again. Preserve sample order and reconcile any overlap at hard cuts. Never report success with a missing part.
4. Request SSE and treat each top-level `text` as the current cumulative transcript for that part. Replace its preview. Flag runaway repetition or a missing tail for retry with shorter parts. Never erase deliberate repetitions solely because the words match. Once all parts finish, replace the entire provisional transcript, including previously finalized streaming sentences. Invalidate stale edits and regenerate from the recovered source with the original settings, dictionary, mode and selection. Commit history and apply the winning result once.
5. If the network is still down, wait with the recording in memory. A file failure offers retry, cancellation or manual local insertion for dictation. Do not loop on invalid credentials or an unsupported request. An LLM failure after successful ASR retries only the LLM. Manual local insertion, Escape or a sensitive field cancels both ASR paths and associated LLM work, including queued retries. Release all audio on confirmed ASR completion, cancellation or abandonment.

Recovery can incur a second ASR charge for speech already streamed. Keep the file request exceptional. See [Qwen integration measurements](qwen-validation.md) for the tested cases.
