# Speech checks with built applications

English · [简体中文](../zh/design/speech-checks.md)

## How the runner works

`make speechcheck` builds the macOS application, the standalone server with the Web console, a macOS voice helper and the Go runner. The runner starts an isolated loopback server on a random port and a desktop process for each worker. Each instance accepts a single recording at a time. The runner sets a random password, signs in, configures models and submits settings through the same HTTP endpoints as the console.

The application accepts 16 kHz mono PCM16 through a private pipe in `--replay-stdin` mode. It uses the Swift client’s preview library, WebSocket transport and recovery logic. The test reads stream events directly, bypassing the visual revision animation. The runner supplies selections and observes the result before paste. Live cases use the audio clock and WebSocket ASR. File cases enter the recovery path directly. The two intentional network failures instead break a real WebSocket connection during capture.

This setup does not exercise physical microphones, global shortcuts, native focus detection, system permissions, third-party editors or the animation frame rate. Parallel throughput measurements do not predict single-user latency.

## Reproduce

Use the [desktop prerequisites](../../README.md) and Codex CLI for the review checks. Allow network access to the configured providers. Supply `SAYIT_LIVE_KEY` for Model Studio TTS and ASR, and `SAYIT_DEEPSEEK_KEY` for [DeepSeek Flash](https://api-docs.deepseek.com/quick_start/pricing/). Use separate credentials. DeepSeek Chat Completions disables thinking. The Codex session requests reasoning effort `none` using the same model via the Responses API.

Alternatively, pass `-bailian` for [DeepSeek V4.1 Flash 1214 on Model Studio](https://help.aliyun.com/en/model-studio/deepseek-v4-1-flash). This option requires only `SAYIT_LIVE_KEY`. Each isolated instance uses it for both speech and text services hosted by Model Studio. The runner does not switch providers or models automatically.

The first two commands build and count cases without calling metered models. Runs with `-out` can incur charges. Start small.

```sh
make speechcheck
build/speechcheck
mkdir -p .runtime/checks
build/speechcheck -workers 2 -limit 16 -out .runtime/checks/speech.jsonl
build/speechcheck -audit .runtime/checks/speech.jsonl
```

Use the same output path to continue the speech suite. It skips recorded IDs, including failures. Use a new path to rerun a subset after a fix. Supply `-match` to filter IDs. The `speech`, `local` and `challenges` suites support resuming. Other suites require empty journals. Use `-tail-ms 350` to add 350 ms of trailing silence for comparison. Combine `-audit` with `-csv` to compare the script, selection, local preview, ASR and edited result. Add `-flagged` to include only cases that need review.

```sh
build/speechcheck -workers 4 -out .runtime/checks/speech.jsonl
build/speechcheck -match '^(literal_|request_|change_)' -out .runtime/checks/recheck.jsonl
build/speechcheck -audit .runtime/checks/speech.jsonl -csv -flagged > .runtime/checks/review.csv
build/speechcheck -suite challenges -out .runtime/checks/challenges.jsonl
build/speechcheck -suite revisions -out .runtime/checks/revisions.jsonl
build/speechcheck -suite agent -out .runtime/checks/agent.jsonl
build/speechcheck -suite evidence -out .runtime/checks/evidence.jsonl
build/speechcheck -suite boundaries -out .runtime/checks/boundaries.jsonl
build/speechcheck -suite maximum -out .runtime/checks/maximum.jsonl
build/speechcheck -suite short -out .runtime/checks/short.jsonl
```

## Local preview only

After building, the `local` suite uses macOS voices and the desktop TinyASR engine. It feeds 50 ms frames without starting a server or loading credentials. Use `-supplement` to fill missing speech IDs from this journal. Existing outcomes, including failures, take precedence. The summary counts nonempty previews under `LocalPreviews`. Only cloud results contribute to `Results` and `Passed`.

```sh
build/speechcheck -suite local -workers 4 -out .runtime/checks/local.jsonl
build/speechcheck -audit .runtime/checks/speech.jsonl -supplement .runtime/checks/local.jsonl
```

## Interpret results

The speech suite contains 81 hand-written scripts and 48 sets of 22 scenarios with ten variations per scenario. The scripts mix clean and spontaneous speech, pauses, changes of mind, literal commands, code-switching, translations, selection changes, formatting, proper names and numeric facts. The runner varies the voice, speed, gain, low-level noise and silence. It uses six Model Studio voices and three macOS voices. Script uniqueness is checked before the run. The SHA-256 of the supplied PCM identifies repeated audio independently of the script ID.

`-audit` counts generated clips, returned results, flagged assertions and observed latency for the main speech suite. Counts are grouped by editor, path, voice, scenario and duration. A pass checks selected facts or forbidden leftovers. It cannot establish general transcription accuracy. Inspect both the raw ASR and the edited text of flagged cases. A different synthesis can produce a different recognition. Count reruns separately. The runner allows three synthesis attempts and one retry for transport or program errors. Each ID records its last outcome. A provider payment error or twelve consecutive program errors pause the main run. The journal contains synthetic text, timing, status and audio digests. The application does not persist audio.

| Suite | Checks |
| --- | --- |
| `challenges` | Send each of 56 scripts through live and file ASR. Check literal instructions, selection edits, corrections, negation, proper names and mixed languages. |
| `revisions` | Leave 2.3 seconds between utterances. Check corrections to earlier speech, independent facts, literal requests and emphasis. |
| `evidence` | Start with 205 manual terms, copy once and confirm ten edits. Verify compression, two corrections from one edit and the disabled state of a manual entry. |
| `agent` | Confirm 30 voice edits with a prefilled 200-entry dictionary. Inspect the queue and dictionary at edits 9, 10, 19, 20, 29 and 30. Verify that switching products teaches no spelling and a repeated correction increments its count. |
| `boundaries` | Feed adjacent utterances, pauses of up to five seconds, long quiet intervals, low and high gain, speech straddling a file split, silence, clicks, a malformed sample, cancellation, style changes and interrupted connections. |
| `maximum` | Play the same five-minute sample over streaming and file transport. Check distinct anchors throughout. Reject an additional 16-bit sample. |
| `short` | For each of 60 short utterances, compare original and silence-padded files with real-time recognition of the original. Inspect failures individually. |

## Recorded speech

The optional recorded-speech suite streams the test split of [Google FLEURS](https://huggingface.co/datasets/google/fleurs/tree/70bb2e84b976b7e960aa89f1c648e09c59f894dd), released under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). It converts the original WAV audio to PCM, submits it to the configured models and records only clip identifiers, digests, durations, statuses and error counts. The downloads can be large.

```sh
build/speechcheck -suite fleurs-zh -limit 64 -out .runtime/checks/zh.jsonl
build/speechcheck -suite fleurs-en -limit 64 -out .runtime/checks/en.jsonl
build/speechcheck -suite fleurs-zh -audit .runtime/checks/zh.jsonl
build/speechcheck -suite fleurs-en -audit .runtime/checks/en.jsonl
```

The runner takes the first distinct reference strings in archive order. It lowercases text, drops punctuation, and counts character edits for Mandarin and word edits for English. Divide total edits by total reference units. The final text may legitimately differ after cleanup. These small samples do not measure conversational, dialect or background-noise performance.

## Validation run on January 2, 2027

The macOS build processed the corpus in batches while prompts and error handling changed. Primary results keep one observation per script. The 10,641 scripts and their PCM digests were all distinct. All 23.74 hours of audio went through the compiled desktop application. Every clip produced a nonempty local preview. Extra suites and reruns are separate.

| Primary path | Inputs | Cloud results | Passed content checks |
| --- | ---: | ---: | ---: |
| Streaming | 1,700 | 1,693 | 1,682 |
| File | 6,261 | 6,236 | 6,191 |
| Local preview only | 2,680 | — | — |
| Total | 10,641 | 7,929 | 7,873 |

Of the 7,961 cloud attempts, 56 returned text that missed a check. Common errors included place names, English product names and homophones. One very short clip yielded no text. Twelve edits stopped when the direct DeepSeek endpoint returned HTTP 402. On Model Studio, all twelve passed a separate rerun using Flash 1214. Later, Model Studio reported account arrears and 19 more recordings failed. Local preview continued independently. No original outcome was replaced with a rerun. The later attempt to repeat the full challenge and five-minute suites on Model Studio was interrupted. The successful observations below come from completed runs.

Among successful live sessions without recovery, median time beyond the recording duration was 1.29 seconds. The 95th percentile was 3.14 seconds. This measure includes process scheduling under concurrent load and excludes pasting.

- **Intent and corrections.** The original 48 challenge scripts passed on both paths after prompt changes. Eight later name controls ran separately with an experimental prompt. All 12 two-part revision cases produced an intermediate draft and passed on both providers. A longer recording with five-second pauses still retained the old budget in one run. The stricter boundary suite flagged this. Fourteen more boundary attempts could not complete during the service interruption.
- **Short speech.** Of 60 very short prompts, 52 original files, 47 padded files and 47 live attempts passed all checks. Live checks also flag unexpected fallback. Silence padding is disabled by default.
- **Duration and recovery.** Both paths retained the anchors in a five-minute clip. The live run emitted 186 ASR updates and six intermediate edits. The client rejected one extra sample. Both intentional disconnects recovered in the earlier boundary run.
- **Dictionary.** Both providers passed the 30-edit queue and the separate copy and multi-term tests using Codex CLI. A product change taught no spelling. A second correction incremented the existing term. A disabled manual entry stayed disabled after compression.
- **FLEURS.** The 64 Mandarin clips contained 2,244 reference characters. Character error rates were 9.71% locally, 1.52% after cloud ASR and 1.52% after editing. The 64 English clips contained 1,356 reference words. Word error rates were 7.89%, 6.12% and 5.83% respectively.
