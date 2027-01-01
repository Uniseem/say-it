# Single-user server and model setup

English · [简体中文](../zh/design/server.md)

One self-hosted instance serves one person across their Mac and Windows devices. The Web console and desktop clients share the same password, settings, dictionary and history. There are no usernames, registration, team roles or separate administrator accounts.

## First connection

1. On the first Web login, the owner sets and confirms the instance password. Permit initialization only once, even if two setup pages are open. Complete setup before exposing the server publicly.
2. In the Web console, manually configure one ASR model and one LLM. Both are required. The setup page shows connection and capability checks for each.
3. The desktop sign-in form asks only for the server address and password. Select the primary language in the Web console or during desktop onboarding, then choose the microphone and shortcut and try [dictation](dictation.md).

Keep provider credentials on the server. Store a password verifier and use revocable sessions. Do not put passwords in URLs, logs or sync payloads. The desktop needs no provider keys.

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
| Models | Provider or protocol, endpoint, model ID, credential if required, optional workspace and region, test and save |
| Language and writing | Required primary language, custom styles and global preferences with [two-way sync](writing-preferences.md) |
| Personal dictionary | Manage entries and see the [200-entry limit](vocabulary.md) |
| History | Search, filter, compare, copy, reprocess, export and delete retained text |
| Instance | Change password, revoke device sessions and set text retention |

Expose exactly two model configurations. TinyASR is bundled with the desktop preview path. The ASR slot receives audio and transport parameters only. The LLM slot handles dictation, selection edits and the dictionary agent in non-thinking mode. Check streaming, cancellation and tool support independently. Report missing tool support for background learning without blocking ordinary input. Never switch providers or models automatically. A user-requested retry stays on the configured model.

## Alibaba Cloud Model Studio integration

On 2026-12-30, [Alibaba Cloud's release list](https://help.aliyun.com/zh/model-studio/newly-released-models) included both Qwen-Audio-4 ASR variants. Select the streaming variant for live dictation. The following options are alternatives for the single ASR slot.

| Model | Input and output | Fit |
| --- | --- | --- |
| [`qwen-audio-4-asr-streaming`](https://help.aliyun.com/zh/model-studio/real-time-speech-recognition-user-guide) | WebSocket binary audio in, revisable intermediate text and final sentences out. The duration column gives no numeric maximum. | Preferred for the 5-minute recording path. Validate continuous capture against the configured region. |
| [`qwen-audio-4-asr`](https://help.aliyun.com/zh/model-studio/non-realtime-speech-recognition-user-guide) | One complete recording up to 5 minutes. URL input supports files up to 2 GB. Base64 requests must fit 10 MB. Optional SSE streams text after the upload. | File mode only. Never persist audio or publish a recording URL to satisfy the API. |

A 5-minute recording of mono 16 kHz, 16-bit PCM occupies 9,600,000 bytes. Base64 expands it to 12,800,000 bytes before JSON overhead. For file mode, compress in memory or split at pauses below both limits. Do not assume the full duration fits a single Base64 request.

### Streaming adapter

1. Open the [WebSocket connection](https://help.aliyun.com/zh/model-studio/qwen-audio-asr-streaming-websocket-api), send `run-task` and wait for `task-started`. Buffer early audio in memory. Send mono PCM at 16 kHz in binary frames. Start testing with 100 ms frames.
2. Keep [automatic language recognition](https://help.aliyun.com/zh/model-studio/qwen-audio-asr-streaming-client-events). Chinese and English support intermediate results. Omit language hints, vocabulary, context and built-in polishing. Only the editing LLM applies the dictionary and writing instructions.
3. Map [server events](https://help.aliyun.com/zh/model-studio/qwen-audio-asr-streaming-server-events) by task ID and `sentence_id`. Ignore heartbeat frames. Replace the provisional span with `payload.output.sentence.text`. On `sentence_end=true`, finalize that sentence and allow LLM work to proceed while recording continues.
4. For a normal stop, send `finish-task`, drain remaining results and wait for `task-finished`. For [manual local insertion](dictation.md), abort the stream and LLM work immediately. Closing the socket does not confirm that the external service stopped computing.
5. On interruption, follow [Alibaba Cloud's recovery guidance](https://help.aliyun.com/zh/model-studio/speech-recognition-best-practices). Start a new task, replay only unconfirmed audio from memory and deduplicate by original audio position.

### Acceptance checks

Test the configured endpoint with a continuous 5-minute recording, Chinese and English in one sentence, a network break mid-word, and an immediate local insertion while a cloud result is in flight. Check final punctuation, sentence ordering, cancellation and single insertion. These are integration checks to run against an authenticated service.
