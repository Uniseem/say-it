# Install the Say It server

English  [简体中文](../zh/design/deployment.md)

The server and Docker image target Linux x86-64. Choose one method. Both include the Web console and Codex CLI. If you only need dictation on one computer, choose Local mode on the desktop and enter both provider keys.

For a guided installation, download **Say-It-Setup.html** from the [release](https://github.com/Uniseem/say-it/releases/latest), open it in a browser and choose Docker Compose or command line. Set the host port and copy the generated commands to the server. The guide runs locally. It does not require credentials.

## 1. Docker Compose

Use Docker Engine with Compose v2. In a new directory download the matching image, Compose file and checksums. For an offline installation, transfer the same three files to the server and start at the checksum commands.

~~~sh
mkdir -p "$HOME/say-it" && cd "$HOME/say-it"
url=https://github.com/Uniseem/say-it/releases/download/v0.1.5
curl -fL --retry 3 "$url/Say-It-Docker-linux-amd64.tar.gz" -o Say-It-Docker-linux-amd64.tar.gz
curl -fL --retry 3 "$url/compose.yaml" -o compose.yaml
curl -fL --retry 3 "$url/SHA256SUMS" -o SHA256SUMS
grep -F "  Say-It-Docker-linux-amd64.tar.gz" SHA256SUMS | sha256sum -c -
grep -F "  compose.yaml" SHA256SUMS | sha256sum -c -
~~~

Continue only if both checks pass. Import the image before starting Compose. The Compose file uses the release tag and disables registry pulls.

~~~sh
docker load -i Say-It-Docker-linux-amd64.tar.gz
docker compose up -d --pull never
docker compose ps
docker compose logs --tail 50 server
~~~

The container listens on port 27863. Docker publishes only the host loopback address by default. If the port is busy, set `SAYIT_PORT=27864` in the project’s `.env` and run the same Compose command again. Keep `SAYIT_BIND=127.0.0.1` for a reverse proxy running on the host. Data lives in the named volume `say-it_data`. Stop with `docker compose down`. The `-v` option deletes this volume.

## 2. Command line

Use the Linux release archive with curl, tar and sha256sum. No Docker, Go or Node.js installation is needed. Keep the bundled `codex` executable next to `say-it-server`.

~~~sh
mkdir -p "$HOME/say-it" && cd "$HOME/say-it"
url=https://github.com/Uniseem/say-it/releases/download/v0.1.5
curl -fL --retry 3 "$url/Say-It-Server-linux-amd64.tar.gz" -o Say-It-Server-linux-amd64.tar.gz
curl -fL --retry 3 "$url/SHA256SUMS" -o SHA256SUMS
grep -F "  Say-It-Server-linux-amd64.tar.gz" SHA256SUMS | sha256sum -c -
~~~

After a successful check, extract and run as an unprivileged user.

~~~sh
tar -xzf Say-It-Server-linux-amd64.tar.gz
./say-it-server -listen 127.0.0.1:27863 -data ./data
~~~

If the port is busy, change `-listen` to `127.0.0.1:27864`. The server prints its URL. Keep the terminal open or use a service manager. Ctrl+C stops the foreground process. On a systemd host you can create `~/.config/systemd/user/say-it.service` with the following contents after stopping the foreground process.

~~~ini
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
~~~

Run `systemctl --user daemon-reload` and `systemctl --user enable --now say-it`. Check `systemctl --user status say-it` and `journalctl --user -u say-it`. User services run while the user manager is active. For unattended startup after reboot, an administrator can enable lingering for the service user.

## Connect and update

1. Open [the console](http://127.0.0.1:27863/) on the host. On a remote machine run `ssh -N -L 27863:127.0.0.1:27863 user@host` from your own computer, then open that URL locally. Use the actual server port. `GET /api/status` reports `setup: true` on a new instance.
2. Set the shared password before allowing outside access. Configure the required Alibaba Cloud Model Studio ASR and DeepSeek connections, test them if desired and save. Model tests can incur charges.
3. Choose Online service in Say It and enter the address and password. For other devices, configure an HTTPS reverse proxy to the loopback listener. A loopback address only works on the same computer or through a tunnel. See [model setup and security](server.md).
4. Before upgrading, stop the service and back up the entire data folder or volume. It contains provider keys and private text. For Compose, load the new image and replace `compose.yaml` from the same release, then start in the same project. For the CLI, replace the binaries together and reuse the same `-data` path. Existing deployments can keep port 8790 with an explicit `-listen` or `SAYIT_PORT`. Keep any proxy and desktop addresses in sync.
