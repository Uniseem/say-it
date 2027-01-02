# <img src="assets/SayIt-small.svg" width="32" alt=""> Say It

**English**  /  [简体中文](README.zh-CN.md)

Say It is an open-source dictation app for macOS and Windows. Speak into any supported text field, or select a passage and say how you want to change it. The desktop displays a local preview, streams corrections and pastes the final text once.

[Download the latest release](https://github.com/Uniseem/say-it/releases/latest)  /  [Docker Compose](#compose)  /  [Linux CLI](#cli)  /  [First login](#connect)  /  [Troubleshooting](#help)

## Install the desktop app

| Platform | Release file | Install |
| --- | --- | --- |
| Apple silicon, macOS 13 or later | [DMG](https://github.com/Uniseem/say-it/releases/latest/download/Say-It-macOS-arm64.dmg) or [ZIP](https://github.com/Uniseem/say-it/releases/latest/download/Say-It-macOS-arm64.zip) | Quit the old app. Drag the signed and notarized app to Applications and open it there. |
| Windows x64 | [Setup](https://github.com/Uniseem/say-it/releases/latest/download/Say-It-Windows-x64-Setup.exe) | Installs for the current user and adds a Start menu shortcut and an uninstall entry. |
| Windows x64, portable | [ZIP](https://github.com/Uniseem/say-it/releases/latest/download/Say-It-Windows-x64.zip) | Extract the entire folder and run `sayit.exe`. Keep the DLLs and models together. |

Windows packages are unsigned. Download from the project release and compare the SHA-256 digest with `SHA256SUMS`.

### Choose a mode

| | Local mode | Online service |
| --- | --- | --- |
| First launch | Enter a Model Studio key and a DeepSeek key | Enter your [server address and password](#server) |
| Settings and dictionary | Stored on this computer | Synced across devices |
| Dictionary review | Bundled Codex CLI on the desktop | Bundled Codex CLI on the server |
| Text history | No server history | Seven days by default |

Both modes need Internet access. TinyASR previews speech on the device. The desktop sends audio straight to Alibaba Cloud Model Studio and text directly to DeepSeek. The optional Say It server handles sync, history and dictionary review.

### Try dictation

1. Select a microphone. On macOS, grant microphone and Accessibility permissions. On Windows, enable microphone access for desktop apps.
2. Focus a text field. Hold the grave/tilde key to the left of the number row, then hold **1**. No Shift is needed. Release **1** to submit, even if you released the first key earlier.
3. In toggle mode, hold the tilde key and tap **1**. Release both, then repeat the chord to finish. Escape cancels. To change the shortcut, use **Recording and shortcuts**. Existing bindings survive upgrades. Restore defaults to use the new chord.
4. To edit, select up to 2,000 characters before starting. For example, select a sentence and say “Translate this into English.” Without a selection, the same words are dictated.
5. Choose Formal (default), Natural, Concise, Classical Chinese or a custom style in the overlay. Choose plain text or Markdown separately.

A recording lasts up to five minutes. If the stream fails, Say It retries from the current in-memory recording in FLAC segments of at most 50 seconds. During delayed or failed dictation you can click **Insert local text**. A confirmed paste restores the previous clipboard if it has not changed. An unconfirmed paste keeps the result on the clipboard and shows a notice for 1.6 seconds. Check the field before pasting again.

<a id="server"></a>
## Install the server

Choose **one** of the following methods on Linux x86-64. Both packages include the Web console and Codex CLI. The default host address is `127.0.0.1:27863`. The commands pin v0.1.5 so the binaries, Compose file and checksums match. Run them in a dedicated directory. Stop if any checksum fails.

The initial password must be 8–72 UTF-8 bytes and cannot be blank. The desktop and console use the same password. The first start saves a bcrypt verifier. Subsequent starts preserve the stored password, including changes made in **Security and storage**.

<a id="compose"></a>
### 1. Docker Compose

Install Docker Engine with Compose v2. Download the three files below. For an offline installation, transfer them together and run the last two checksum commands from their directory. The release includes the image itself.

```sh
mkdir -p "$HOME/say-it" && cd "$HOME/say-it"
url=https://github.com/Uniseem/say-it/releases/download/v0.1.5
curl -fL --retry 3 "$url/Say-It-Docker-linux-amd64.tar.gz" -o Say-It-Docker-linux-amd64.tar.gz
curl -fL --retry 3 "$url/compose.yaml" -o compose.yaml
curl -fL --retry 3 "$url/SHA256SUMS" -o SHA256SUMS
grep -F "  Say-It-Docker-linux-amd64.tar.gz" SHA256SUMS | sha256sum -c -
grep -F "  compose.yaml" SHA256SUMS | sha256sum -c -
```

**Set the password before starting.** In `compose.yaml` replace the entire `SAYIT_PASSWORD` value with your own quoted password. For example, the service should have this structure. Never use the example text as a password.

```yaml
    environment:
      SAYIT_PASSWORD: 'REPLACE_WITH_YOUR_OWN_PASSWORD'
```

Alternatively, leave the required variable in the supplied file and define `SAYIT_PASSWORD` in an adjacent `.env`. Keep the file private (`chmod 600`) and out of Git. Docker administrators can inspect container environment variables. Escape literal dollar signs in Compose YAML as `$$`. Compose refuses to start with the supplied template if the variable is missing or empty.

```sh
docker load -i Say-It-Docker-linux-amd64.tar.gz
docker compose up -d --pull never
docker compose ps
docker compose logs --tail 50 server
```

The container listens on port 27863. To change the **host** port, set `SAYIT_PORT=27864` in `.env` and rerun `docker compose up -d --pull never`. Leave `SAYIT_BIND=127.0.0.1` when using a reverse proxy on the same host. The service restarts automatically. Data lives in the named volume `say-it_data`. Use `docker compose down` to stop. Adding `-v` deletes the volume.

<a id="cli"></a>
### 2. Command line

Use curl, tar and sha256sum. The binary runs without Docker, Go or Node.js. Keep `codex` next to `say-it-server`.

```sh
mkdir -p "$HOME/say-it" && cd "$HOME/say-it"
url=https://github.com/Uniseem/say-it/releases/download/v0.1.5
curl -fL --retry 3 "$url/Say-It-Server-linux-amd64.tar.gz" -o Say-It-Server-linux-amd64.tar.gz
curl -fL --retry 3 "$url/SHA256SUMS" -o SHA256SUMS
grep -F "  Say-It-Server-linux-amd64.tar.gz" SHA256SUMS | sha256sum -c -
```

**Interactive setup** is the default. Extract the archive and run the server as an unprivileged user. Enter the password twice at the hidden prompts. The program prints the console URL and stays in the foreground. Ctrl+C stops it.

```sh
tar -xzf Say-It-Server-linux-amd64.tar.gz
./say-it-server -listen 127.0.0.1:27863 -data ./data
```

**Noninteractive first start.** After extracting, use the following command instead. Replace the example with your password. The value can appear in shell history and process listings. Prefer the hidden prompts on shared hosts.

```sh
./say-it-server -data ./data -password 'REPLACE_WITH_YOUR_OWN_PASSWORD'
```

After initialization, omit `-password` and reuse the same data directory. Set `-listen 127.0.0.1:27864` to use another port. Use `-cert` and `-key` together for built-in TLS.

<details>
<summary>Run continuously with systemd</summary>

Stop the foreground instance after setup. Save this as `~/.config/systemd/user/say-it.service`, adjusting the paths and port as needed.

```ini
[Unit]
Description=Say It server
After=network-online.target

[Service]
WorkingDirectory=%h/say-it
ExecStart=%h/say-it/say-it-server -listen 127.0.0.1:27863 -data %h/say-it/data
Restart=on-failure
UMask=0077

[Install]
WantedBy=default.target
```

```sh
systemctl --user daemon-reload
systemctl --user enable --now say-it
systemctl --user status say-it
journalctl --user -u say-it
```

For unattended startup, an administrator can enable lingering for the service user.

</details>

<a id="connect"></a>
## First login and model setup

1. Open [the console](http://127.0.0.1:27863/) on the server host. For a remote server, run `ssh -N -L 27863:127.0.0.1:27863 user@host` from your computer and open the same URL locally. Replace the host and port as needed.
2. Sign in with the password you set during installation. Follow **Model connections** to enter the two keys and save. Testing connections calls the providers and may incur charges.
3. Select **Online service** on the desktop. For other devices, use an HTTPS reverse proxy forwarding to the server’s loopback address. Use the public URL with its path prefix and port. HTTP sends credentials in clear text. Connect only to a trusted server.
4. The first desktop connection downloads configured keys. Missing server keys are filled from the local profile. Dictionary entries merge by exact spelling. Above 200 entries the server asks the agent to compress the merged list.

| Connection | Default model | Endpoint |
| --- | --- | --- |
| Model Studio streaming ASR | `qwen-audio-4-asr-streaming` | WebSocket, selected by region and workspace |
| Model Studio file recovery | `qwen-audio-4-asr` | HTTPS, selected by region and workspace |
| DeepSeek | `deepseek-flash` | `https://api.deepseek.com` |

A Model Studio key and both ASR model names are required. Advanced settings accept custom model IDs and compatible URLs. Enter credentials again after changing endpoints. The editor and dictionary agent use the same non-thinking model. Review needs Responses tool support. Every ten applied selection edits start one isolated review. Ordinary dictation and copy-only outcomes are excluded.

## Storage and updates

- Desktop keys are stored in macOS Keychain or encrypted with Windows DPAPI. Pending local edits stay encrypted on the device. Successful review removes them, and rows older than seven days are excluded. Changing the text endpoint clears pending edits.
- The server stores provider keys in plaintext in SQLite, alongside settings and text history, including selections and spoken instructions. Protect the data directory and backups. Say It does not retain recordings. Providers have their own retention policies.
- Both desktop apps check GitHub for stable releases at startup and daily. Click the update button in the upper right to download, verify and restart. You can cancel the download. The server does not self-update.
- Stop the server and back up the entire directory or volume before upgrades. For Compose, import the new image, use its matching Compose file and keep the same project, password configuration and volume. For CLI, replace both binaries and reuse the previous `-data` path. Existing deployments can keep port 8790 with `-listen` or `SAYIT_PORT`.

<a id="help"></a>
## Troubleshooting

| Symptom | Check |
| --- | --- |
| Port already in use | Change the host port and update the SSH tunnel, proxy and desktop URL. |
| Compose cannot find the image | Run `docker load` with the matching release archive. Compose does not pull from a registry. |
| Password rejected after restart | Check that the original directory or volume is mounted. Startup settings never reset an existing password. |
| The console is unreachable | Run `curl -fsS http://127.0.0.1:27863/api/status` on the host. After setup the response contains `"setup":false`. |
| Text is missing | Check focus and permissions. Use Copy if the target changed. On macOS, WeChat can expose only the window. Verify the chat and text before pasting manually. |

## Development

The server uses Go 1.27.5 and embeds the React console. Install Node.js 22.13 or later, npm and Make. Run `make server` followed by `./build/say-it-server -data .runtime/data`. Run `make test` for the offline binaries and `cd web && npm run test:ui` for Chrome tests.

Desktop builds use Python 3, Rust and [pinned TinyASR packs](https://github.com/dkaraush/tinyasr/tree/82df8aaa266baacd80f54f80459028dd24e55b31). On macOS use the macOS 26 SDK and `make check-mac`. Windows uses WinUI 3, .NET 8 and MSVC through Gitea Actions. Run `make icons` on macOS to export the [main](assets/SayIt.svg) and [compact](assets/SayIt-small.svg) SVGs to PNG, ICNS and ICO. See the [Codex CLI notices](scripts/codex/NOTICE) and [speech checks](docs/design/speech-checks.md).

## Design documents

- [Single-user server and model setup](docs/design/server.md)
- [Desktop dictation and voice editing](docs/design/dictation.md)
- [Personal dictionary and batch review](docs/design/vocabulary.md)
- [Writing styles, output formats and sync](docs/design/writing-preferences.md)
- [Documentation index](docs/README.md)
- [Contribution, push and release rules](AGENTS.md)

The same source is available on [GitHub](https://github.com/Uniseem/say-it) and [Gitea](https://gitea.anylocate.cc/Uniseem/say-it).
