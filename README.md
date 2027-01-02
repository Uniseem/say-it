# say-it

English  [简体中文](README.zh-CN.md)

Say It is an open-source dictation app for macOS and Windows. Use the same shortcut to dictate at the cursor or edit selected text by voice. The macOS client uses SwiftUI and AppKit. The Windows client uses C#, WinUI 3 and Win32. Both run TinyASR locally. The desktop connects directly to both models. The optional Go server hosts the React console, syncs settings, retains text and runs dictionary review. Qwen-Audio-4 transcribes audio. A separate language model edits the transcript or applies a spoken instruction to the selection.

Choose **Local mode** or **Online service** at first launch. Local mode needs just two keys, one for Alibaba Cloud Model Studio and one for DeepSeek. macOS stores the profile in Keychain. Windows encrypts it with current-user DPAPI. Local mode resumes on launch without a Say It server. Online service uses an address and password for sync and text history. Both modes need Internet access. The desktop sends audio directly to Model Studio and transcripts and selections directly to DeepSeek.

Model Studio requires a key and both model IDs. The defaults are `qwen-audio-4-asr-streaming` and `qwen-audio-4-asr`. Local advanced settings and the Web console accept custom ASR model names and separate streaming and file URLs, plus a DeepSeek model name and API base. Empty ASR URLs use the region and workspace. Custom endpoints must implement the respective protocols. Reenter credentials when changing their destinations.

## Install the server

Start with the [installation guide](docs/design/deployment.md) or open **Say-It-Setup.html** from [GitHub Releases](https://github.com/Uniseem/say-it/releases/latest). The guide generates commands for Docker Compose and the Linux CLI. Both default to `127.0.0.1:27863`. Docker users download the image archive and `compose.yaml` from the same release, then run `docker load` before starting Compose. The desktop app can also run without this service.

## Run the development build

Install Go 1.27.5, Node.js 22.13 or later with npm, and Make. Run these commands from the repository root.

```sh
make server
./build/say-it-server -data .runtime/data
```

Open [the local console](http://127.0.0.1:27863) and set the instance password before exposing the service. Configure a Model Studio key for both ASR endpoints and a DeepSeek Chat Completions endpoint, model ID and key. The connection check uses synthetic requests that may incur charges. The desktop needs only the server address and password.

The server binds to loopback by default. Use `-listen`, `-cert` and `-key` for HTTPS, or forward HTTP traffic through a TLS reverse proxy. Protect the data directory and its backups. SQLite stores model credentials in plaintext, a bcrypt password verifier and text history, including selections and spoken instructions. Text expires after seven days by default. The application buffers audio in memory. External providers receive the data needed for inference and have their own retention policies.

## Desktop

On macOS, open the DMG, drag Say It to Applications and launch the installed copy. Quit the old version before replacing it. On Windows, run `Say-It-Windows-x64-Setup.exe` for a per-user installation with a Start menu shortcut and an uninstaller. Extracting the portable ZIP creates no shortcuts.

To record a shortcut, press F1 through F20 or hold a modifier and press the main key. On Mac, you can also pick a function key from the menu. Hold Fn when using function keys if your keyboard normally controls volume or brightness. Escape cancels recording. Use different shortcuts for dictation and paste.

Desktop builds use Python 3, Rust with Cargo and the native platform tools. Neither desktop client requires Go. The build fetches the [pinned TinyASR source and model packs](https://github.com/dkaraush/tinyasr/tree/82df8aaa266baacd80f54f80459028dd24e55b31), checks Git blob IDs and builds the native library. The included packs cover Simplified and Traditional Chinese, English, Russian and Ukrainian.

The [app icon](assets/SayIt.svg) and [small icon](assets/SayIt-small.svg) are SVG sources. Run `make icons` on macOS to regenerate the ICNS, multi-size ICO and PNGs for the desktop apps and console.

- **macOS** — Run `make mac` locally with the macOS 26 SDK and Xcode Command Line Tools. The app targets macOS 13 or later. Open `build/Say It.app`. This is an ad hoc signed development build.
- **Windows** — Dispatch **Windows desktop** on `main` in Gitea Actions. The `nl-windows` runner builds the x64 app with .NET 8, the Windows App SDK, Rust MSVC and Visual Studio C++ tools. Extract the entire `Say-It-Windows-x64.zip` archive and launch `sayit.exe`. Keep the DLLs and the `models` folder alongside it.

Choose local mode or sign in, select a microphone and shortcut, then enable recording. The default is hold Shift+W. While shortcuts are enabled, the focused app does not receive the matching W keystroke. Choose another shortcut if you need to type uppercase W with Shift. Signing in or entering local mode restores enabled shortcuts. An explicit pause persists across launches. Turn off hold mode to toggle recording. Press Escape to cancel. Select text first to edit it. The overlay streams corrections and pastes the final result once. If the target changes before insertion, use Copy. An unconfirmed paste leaves the text on the clipboard and shows an 800 ms notice. WeChat on macOS may expose only the window. Verify the conversation and check for inserted text before pasting manually. The local insertion button is available only for delayed or failed dictation.

A single session lasts up to five minutes. If streaming fails, the client retains the full recording in memory until stop and resends it. The client sends FLAC parts of at most 50 seconds, cutting near quiet intervals. A rejected or incomplete long part can be retried once in shorter pieces. See [measurements and limitations](docs/design/qwen-validation.md).

## Dictionary review and checks

All three release packages include [Codex CLI](scripts/codex/NOTICE) 0.180.0. The desktop runs it in local mode and the server runs it in online mode. Every ten confirmed selection replacements start a fresh review using the configured DeepSeek model. Only those selections, instructions and results enter the review. Dictation and copy-only results are excluded. Local pending edits stay encrypted on the device. Successful review removes them, and edits older than seven days are excluded. Changing the text endpoint clears pending edits. Review requires Responses tool calls. Dictation continues if review fails. Development servers can load Codex CLI from PATH.

The default editor is [DeepSeek Flash](https://api-docs.deepseek.com/quick_start/pricing/). Both editing and Codex review use non-thinking mode. This setting applies to new instances. Saved endpoints are unchanged. New devices start in Formal. Natural, Concise and Classical Chinese are also available.

Run `make check-mac` on the Mac to test the compiled Swift app against a loopback WebSocket server. The Windows workflow runs `sayit.exe --verify-offline` before packaging.

Run `make test` to build and run the offline test binaries and build the console. See [speech checks](docs/design/speech-checks.md) for metered tests through the compiled macOS client and server, reproducible audio cases, and the dictionary review queue.

## Design documents

- [Single-user server and model setup](docs/design/server.md)
- [Desktop dictation and voice editing](docs/design/dictation.md)
- [Personal dictionary and batch review](docs/design/vocabulary.md)
- [Writing styles, output formats and sync](docs/design/writing-preferences.md)
- [Documentation index](docs/README.md)
- [Contribution, push and release rules](AGENTS.md)

The same source is available on [GitHub](https://github.com/Uniseem/say-it) and [Gitea](https://gitea.anylocate.cc/Uniseem/say-it).
