# Qwen-Audio-4 integration measurements

English · [简体中文](../zh/design/qwen-validation.md)

On 2027-01-02, a standalone client exercised the live Alibaba Cloud Model Studio endpoints. The recommended [recovery design](server.md) keeps the whole recording in desktop memory and replaces an interrupted transcript from the beginning. For long recordings, split the file requests before sending them.

## Method

- Generate synthetic Mandarin dialogue with [Qwen TTS](https://help.aliyun.com/zh/model-studio/qwen-tts-api), using `qwen3-tts-flash` and the Cherry and Ethan voices. Include Windows, Markdown, a spoken correction and a synthetic numeric marker.
- Resample to 16 kHz mono PCM16 in memory. Send 100 ms frames at real-time speed to [`qwen-audio-4-asr-streaming`](https://help.aliyun.com/zh/model-studio/qwen-audio-asr-streaming-websocket-api). Start the first-text timer immediately before audio transmission, after task setup. Measure finalization from sending the finish event to task completion.
- For [`qwen-audio-4-asr`](https://help.aliyun.com/zh/model-studio/non-realtime-speech-recognition-user-guide), submit in-memory FLAC as a Base64 data URI. Time the HTTP request through the final SSE response, excluding encoding and synthesis. No ASR prompt, dictionary or language hint was supplied. No local audio files were created.

## Interrupted dialogue

| Case | Observation |
| --- | --- |
| 18.74 s baseline | Setup took 0.170 s. First text took 0.468 s. There were 36 provisional updates, including 11 revisions that did not simply extend the previous text. Finalization took 0.223 s. |
| Same audio, disconnect at 9.7 s | The socket closed after 18 provisional updates and no final sentence. Full file recognition after stop took 0.654 s. The final 88 characters exactly matched the live baseline, including the last number. |
| 12.16 s, disconnect at 6.2 s | The first sentence had finalized. A separate capture loop retained all 389,120 bytes across the interruption. File recognition took 0.572 s. The blue folder, north gate and green umbrella appeared once each in order. |
| 10.85 s, inspect file events | The 4 successive top-level text values contained 13, 28, 39 and 51 characters. Each included the preceding text. Appending every response would duplicate content. |

Only the 12.16 s case simulated capture in parallel with the interrupted upload. The socket was closed deliberately. These tests did not disable the host network.

## Five-minute boundary

| Test | Result |
| --- | --- |
| 300 s of repeated speech with a distinct ending, live | One connection completed. First text took 0.465 s. It returned 546 provisional updates and 17 final sentences. The last marker was 7296. Finalization took 0.160 s. |
| Same 300 s as a single file | The 6,071,904-byte request fit the size limit. The first event took 61.985 s. After 180.712 s the output reached 32,767 characters with excessive repetition and no final marker. **Failed the content check.** |
| Separate 300 s fixture, split into 6 equal requests | The same 50 s test block was repeated 6 times. All 6 requests preserved the expected phrase counts and the final marker. Each took 0.931–1.789 s. |
| Local size check only | A 300 s high-entropy PCM sample produced a 12,815,796-byte encoded request. Two 150 s halves each fit in 6,407,980 bytes. No noise was uploaded. |

Use 50 s as a starting point for file recovery. The split fixture used fresh synthesis and deliberate pauses. It demonstrates repeatability on that block, not an accuracy guarantee for arbitrary cuts. The long file failure was observed on repetitive audio. Its cause remains unverified.

The tests covered ASR endpoints and simulated interruptions. Desktop microphones, TinyASR, the self-hosted relay, LLM integration, cancellation races and insertion into real applications still require end-to-end testing.

## Go client and server checks

The development build used synthetic Mandarin, local TinyASR, the Go WebSocket service and Qwen Plus. The following timings come from one run with Go's race detector enabled. They include speech playback at real-time speed, starting with the first PCM frame. They exclude local model loading, microphone startup and the final paste.

| Case | Observed result |
| --- | --- |
| Normal streaming | First local text at 329 ms. Final text at 4.43 s. |
| Disconnect 1.6 s into the stream | First local text at 320 ms. The client continued accepting audio and recovered the entire recording at stop. Final text at 5.12 s. Both paths produced “明天下午4点开会。” |
| 60 s of audio with speech at the beginning and after 50 s | Both parts survived file recognition in order. One earlier request received HTTP 400. The server now retries rejected or incomplete long parts once. A simulated rejection verified the shorter retry, and subsequent live runs passed. |
| 300 s transport and codec checks | A local WebSocket test double received the complete 9,600,000-byte recording after interruption. Decoded FLAC samples matched the input exactly. These tests did not call the provider. |
| Spelling and learning | A clear spelling instruction changed “Git Tea” to “Gitea”. Replaying an ASR error with “JITEA” produced “Jitea” without a dictionary and “Gitea” with a matching entry. In a separate batch with nine tone changes and one spelling correction, Codex CLI proposed only “Gitea”. |

The Go tests use generated audio and synthetic selections. They do not establish microphone quality, global shortcut behavior or paste compatibility across native applications.
