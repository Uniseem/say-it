# 安装 Say It 服务端

[English](../../design/deployment.md)  简体中文

服务端程序和 Docker 镜像适用于 Linux x86-64。两种方式任选一种，都包含 Web 管理后台与 Codex CLI。只在一台电脑上听写时，可直接选择桌面端的本地模式并填写两把模型密钥。

需要图形引导时，从[发行页](https://github.com/Uniseem/say-it/releases/latest)下载 **Say-It-Setup.html**，在浏览器中打开，选择 Docker Compose 或命令行，填写主机端口。将生成的命令复制到服务器终端执行。向导可以离线打开，无需输入任何密钥。

## 1. Docker Compose 安装

需要 Docker Engine 和 Compose v2。在新目录下载同一版本的镜像、Compose 文件和校验清单。离线安装时，先将这三个文件传到服务器，再从校验命令开始执行。

~~~sh
mkdir -p "$HOME/say-it" && cd "$HOME/say-it"
url=https://github.com/Uniseem/say-it/releases/download/v0.1.5
curl -fL --retry 3 "$url/Say-It-Docker-linux-amd64.tar.gz" -o Say-It-Docker-linux-amd64.tar.gz
curl -fL --retry 3 "$url/compose.yaml" -o compose.yaml
curl -fL --retry 3 "$url/SHA256SUMS" -o SHA256SUMS
grep -F "  Say-It-Docker-linux-amd64.tar.gz" SHA256SUMS | sha256sum -c -
grep -F "  compose.yaml" SHA256SUMS | sha256sum -c -
~~~

两项校验都通过后，先导入镜像，再启动服务。Compose 固定使用发行版对应的镜像标签，不从镜像仓库拉取。

~~~sh
docker load -i Say-It-Docker-linux-amd64.tar.gz
docker compose up -d --pull never
docker compose ps
docker compose logs --tail 50 server
~~~

容器内部端口为 27863，默认只映射到主机回环地址。如果端口已被占用，在项目目录的 `.env` 中设置 `SAYIT_PORT=27864` 并重新执行启动命令。反代运行在宿主机上时保留 `SAYIT_BIND=127.0.0.1`。数据保存在 `say-it_data` 卷。执行 `docker compose down` 可停止服务，添加 `-v` 会删除数据卷。

## 2. 命令行安装

使用 curl、tar 和 sha256sum 即可，无需安装 Docker、Go 或 Node.js。解压后请将 `codex` 和 `say-it-server` 放在同一目录。

~~~sh
mkdir -p "$HOME/say-it" && cd "$HOME/say-it"
url=https://github.com/Uniseem/say-it/releases/download/v0.1.5
curl -fL --retry 3 "$url/Say-It-Server-linux-amd64.tar.gz" -o Say-It-Server-linux-amd64.tar.gz
curl -fL --retry 3 "$url/SHA256SUMS" -o SHA256SUMS
grep -F "  Say-It-Server-linux-amd64.tar.gz" SHA256SUMS | sha256sum -c -
~~~

校验成功后，用普通用户解压并启动。

~~~sh
tar -xzf Say-It-Server-linux-amd64.tar.gz
./say-it-server -listen 127.0.0.1:27863 -data ./data
~~~

端口冲突时，将 `-listen` 后的地址改为 `127.0.0.1:27864`。启动后终端会显示管理后台地址。前台运行需保持终端打开，按 Ctrl+C 停止。如需用 systemd 管理，先停止前台进程，再创建 `~/.config/systemd/user/say-it.service`。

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

运行 `systemctl --user daemon-reload` 与 `systemctl --user enable --now say-it`。用 `systemctl --user status say-it` 查看状态，用 `journalctl --user -u say-it` 查看日志。用户级服务依赖该用户的服务管理器。需要重启后无人登录也能运行时，可由管理员为服务用户启用 lingering。

## 连接与升级

1. 在服务所在主机打开[管理后台](http://127.0.0.1:27863/)。远程部署时，在自己电脑上运行 `ssh -N -L 27863:127.0.0.1:27863 user@host`，再用本机浏览器打开上述地址。端口请按实际配置替换。新实例访问 `GET /api/status` 会返回 `setup: true`。
2. 对外开放前先设置服务密码。按引导填写必需的阿里云百炼 ASR 和 DeepSeek 配置并保存。可按需测试连接，调用模型可能产生费用。
3. 桌面端选择「在线服务」，填写服务地址和密码。其他电脑连接时，建议用 HTTPS 反代到回环地址。本机回环地址仅适用于同一台设备或 SSH 隧道。详见[模型配置与安全说明](server.md)。
4. 升级前停止服务并完整备份数据目录或数据卷，注意保护其中的密钥和文字记录。Compose 部署请导入新镜像并替换同版本 `compose.yaml`，在原项目中启动。命令行部署请同时替换两个程序，沿用原 `-data` 路径。已有服务可通过 `-listen` 或 `SAYIT_PORT` 保留旧端口 8790。更改端口后请同步更新反代与桌面连接地址。
