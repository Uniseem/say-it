# <img src="assets/SayIt-small.svg" width="32" alt=""> Say It

[English](README.md)  /  **简体中文**

Say It 是一款面向 macOS 和 Windows 的开源语音输入应用。把光标放进输入框，按住快捷键说话即可听写。选中一段文字再说出要求，就能修改选区。悬浮窗先显示本机预览，再逐步更新识别和整理结果，最后只粘贴一次。

[下载最新版](https://github.com/Uniseem/say-it/releases/latest)  /  [Docker Compose 安装](#compose)  /  [命令行安装](#cli)  /  [首次登录](#connect)  /  [常见问题](#help)

## 安装桌面端

| 平台 | 下载 | 安装方式 |
| --- | --- | --- |
| Apple 芯片，macOS 13 及以上 | [DMG](https://github.com/Uniseem/say-it/releases/latest/download/Say-It-macOS-arm64.dmg) 或 [ZIP](https://github.com/Uniseem/say-it/releases/latest/download/Say-It-macOS-arm64.zip) | 退出旧版，将 Say It 拖到「应用程序」，从那里启动。应用已签名并通过公证。 |
| Windows x64 安装版 | [Setup](https://github.com/Uniseem/say-it/releases/latest/download/Say-It-Windows-x64-Setup.exe) | 为当前用户安装，自动添加开始菜单快捷方式和卸载入口。 |
| Windows x64 便携版 | [ZIP](https://github.com/Uniseem/say-it/releases/latest/download/Say-It-Windows-x64.zip) | 完整解压后启动 `sayit.exe`，保留同目录下的 DLL 和模型文件。 |

Windows 安装包未签名。请从项目发行页下载，并用同一版本的 `SHA256SUMS` 核对文件。

### 选择使用方式

| | 本地模式 | 在线服务 |
| --- | --- | --- |
| 首次启动 | 填入百炼和 DeepSeek 两把密钥 | 填入[自托管服务](#server)的地址和密码 |
| 偏好与词典 | 保存在这台电脑上 | 多台设备同步 |
| 词典学习 | 桌面端内置 Codex CLI | 服务端内置 Codex CLI |
| 文字记录 | 不同步到服务端 | 默认保留 7 天 |

两种模式都需要联网。TinyASR 在电脑上实时预览，桌面端将音频直发阿里云百炼，文字和选区直发 DeepSeek。自托管服务负责同步、文字留存和词典复核，音频不经过它。

### 第一次听写

1. 选择麦克风。macOS 需要麦克风和辅助功能权限，Windows 需要允许桌面应用访问麦克风。
2. 将光标放进输入框。**先按住键盘左上角的波浪键，再按住主键区的 1**，不需要 Shift。松开 `1` 提交。先松开波浪键时会继续录音。
3. 使用切换模式时，按住波浪键并轻敲 `1` 开始录音，两键都可以松开。再次按住波浪键并敲 `1` 结束。按 Esc 取消。升级保留已有快捷键，要使用新组合，请在「录音与快捷键」中恢复默认。
4. 想改写文字时，先选中不超过 2,000 字的内容，再说「翻译成英文」等要求。没有选区时会直接听写这句话。
5. 在悬浮窗切换正式、自然、简洁、文言文或自定义风格。新设备默认正式。输出格式可单独选择纯文本或 Markdown。

单次录音最长 5 分钟。实时识别中断时，桌面端会用内存中的本次录音恢复，按不超过 50 秒的 FLAC 片段重传。普通听写延迟或失败时，可以点「使用本地结果」。确认粘贴成功后会恢复原剪贴板内容。无法确认时，成稿留在剪贴板中，提示 1.6 秒后收起。请先核对输入框，避免重复粘贴。

<a id="server"></a>
## 安装服务端

在 Linux x86-64 上从以下方式中**任选一种**。两个发行包都已包含 Web 管理后台和 Codex CLI，默认地址为 `127.0.0.1:27863`。以下命令使用同一版本 v0.1.5，确保程序、Compose 文件和校验清单匹配。请在独立目录执行，校验失败时停止安装。

服务密码为 8 至 72 个 UTF-8 字节，不能全是空白字符。桌面端和管理后台共用这个密码。首次启动会保存 bcrypt 校验值，之后重启沿用已有密码，不会覆盖你在「安全与存储」里修改过的密码。

<a id="compose"></a>
### 1. Docker Compose 安装

准备 Docker Engine 和 Compose v2。下载以下三个文件。离线安装时，将文件一起传到服务器，进入所在目录后执行最后两行校验命令即可。镜像已经包含在发行文件里。

```sh
mkdir -p "$HOME/say-it" && cd "$HOME/say-it"
url=https://github.com/Uniseem/say-it/releases/download/v0.1.5
curl -fL --retry 3 "$url/Say-It-Docker-linux-amd64.tar.gz" -o Say-It-Docker-linux-amd64.tar.gz
curl -fL --retry 3 "$url/compose.yaml" -o compose.yaml
curl -fL --retry 3 "$url/SHA256SUMS" -o SHA256SUMS
grep -F "  Say-It-Docker-linux-amd64.tar.gz" SHA256SUMS | sha256sum -c -
grep -F "  compose.yaml" SHA256SUMS | sha256sum -c -
```

**启动前必须配置密码。** 打开 `compose.yaml`，将 `SAYIT_PASSWORD` 冒号后面的内容完整替换成自己的密码，保留引号。下面仅展示配置格式，不要直接使用示例值。

```yaml
    environment:
      SAYIT_PASSWORD: 'REPLACE_WITH_YOUR_OWN_PASSWORD'
```

也可保留文件中的必填变量，在同目录的 `.env` 中定义 `SAYIT_PASSWORD`。请用 `chmod 600` 限制密码文件的访问权限，不要提交到 Git。Docker 管理员可以查看容器环境变量。直接写入 Compose 文件时，密码中的 `$` 请写成 `$$`。默认模板在密码缺失或为空时会拒绝启动。

```sh
docker load -i Say-It-Docker-linux-amd64.tar.gz
docker compose up -d --pull never
docker compose ps
docker compose logs --tail 50 server
```

容器内部端口固定为 27863。主机端口被占用时，在 `.env` 中写入 `SAYIT_PORT=27864`，再次运行 `docker compose up -d --pull never`。同机反向代理保留 `SAYIT_BIND=127.0.0.1`。服务启动后会在后台运行，数据存放在 `say-it_data` 卷里。用 `docker compose down` 停止服务，**加上 `-v` 会删除数据卷**。

<a id="cli"></a>
### 2. 命令行安装

需要 curl、tar 和 sha256sum，无需 Docker、Go 或 Node.js。请将 `codex` 和 `say-it-server` 保留在同一目录。

```sh
mkdir -p "$HOME/say-it" && cd "$HOME/say-it"
url=https://github.com/Uniseem/say-it/releases/download/v0.1.5
curl -fL --retry 3 "$url/Say-It-Server-linux-amd64.tar.gz" -o Say-It-Server-linux-amd64.tar.gz
curl -fL --retry 3 "$url/SHA256SUMS" -o SHA256SUMS
grep -F "  Say-It-Server-linux-amd64.tar.gz" SHA256SUMS | sha256sum -c -
```

**交互式安装**适合手动部署。用普通用户解压并启动，按终端提示输入两次密码。输入时不显示字符。设置完成后会打印管理后台地址。保持终端打开即可运行，按 Ctrl+C 停止。

```sh
tar -xzf Say-It-Server-linux-amd64.tar.gz
./say-it-server -listen 127.0.0.1:27863 -data ./data
```

**通过参数设置初始密码**适合不方便交互输入的环境。解压后将以下示例值换成自己的密码，用这条命令启动。密码参数可能出现在命令历史和进程列表中，多人共用服务器时建议选择交互式输入。

```sh
./say-it-server -data ./data -password 'REPLACE_WITH_YOUR_OWN_PASSWORD'
```

初始化后可省略 `-password`，重启时记得使用相同的数据目录。端口被占用时，可指定 `-listen 127.0.0.1:27864`。需要内置 HTTPS 时同时指定 `-cert` 和 `-key`。

<details>
<summary>用 systemd 保持后台运行</summary>

先按上面的方式初始化密码，再停止前台进程。创建 `~/.config/systemd/user/say-it.service`，按需修改目录和端口。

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

如果需要重启后无人登录也能运行，可以请管理员为服务用户开启 lingering。

</details>

<a id="connect"></a>
## 首次登录与模型配置

1. 在服务所在主机打开[管理后台](http://127.0.0.1:27863/)。远程部署时，在自己的电脑上运行 `ssh -N -L 27863:127.0.0.1:27863 user@host`，再从本机打开上述地址。请按实际情况替换用户名、主机和端口。
2. 用部署时设置的密码登录。按「模型连接」引导填入两把密钥并保存。按需测试连接，调用模型可能产生费用。
3. 桌面端选择「在线服务」。其他设备连接时，建议将 HTTPS 反代到服务器回环地址，再填入完整的对外地址，保留端口和路径前缀。HTTP 会明文传输凭据，只连接自己信任的服务器。
4. 首次连接会下载服务端已有的密钥。服务端缺少的密钥由本机补齐。个人词典按拼写合并，合并后超过 200 条时由服务端 Agent 压缩。

| 连接 | 默认模型 | 地址 |
| --- | --- | --- |
| 百炼实时识别 | `qwen-audio-4-asr-streaming` | 根据地域和工作空间选择 WebSocket 端点 |
| 百炼文件兜底 | `qwen-audio-4-asr` | 根据地域和工作空间选择 HTTPS 端点 |
| DeepSeek | `deepseek-flash` | `https://api.deepseek.com` |

百炼密钥和两个识别模型名必填。高级设置允许更改模型名和兼容端点。修改端点后请重新输入密钥。文字整理和词典 Agent 复用同一个非思考模型，复核需要 Responses 工具调用能力。每 10 次已确认的选区修改触发一批独立复核。普通听写和仅复制的结果不参与学习。

## 数据与更新

- macOS 将密钥存入钥匙串，Windows 使用当前用户的 DPAPI 加密。本地待复核文字加密保存在这台设备上，复核完成后移除，超过 7 天的修改不再参与学习。更改文字模型端点会清空待复核队列。
- 服务端的 SQLite 数据库以明文保存模型密钥，也保存设置、文字记录、选区和口述指令。请保护数据目录和备份。Say It 不留存录音，模型服务商有各自的数据保留政策。
- 两个桌面端都会在启动时和运行期间每天检查 GitHub 正式版。发现新版后，点击右上角更新按钮即可下载、校验并重启，下载中可以取消。服务端不会自行更新。
- 服务端升级前请停止服务并备份完整目录或数据卷。Compose 用户导入新镜像，使用同版本 Compose 文件，沿用项目名、密码配置和数据卷。命令行用户同时替换两个程序并沿用原 `-data` 目录。已有部署可通过 `-listen` 或 `SAYIT_PORT` 保留旧端口 8790。

<a id="help"></a>
## 常见问题

| 现象 | 排查方式 |
| --- | --- |
| 端口被占用 | 修改主机端口，同步更新 SSH 隧道、反代和桌面地址。 |
| Compose 找不到镜像 | 用同版本的压缩包执行 `docker load`，Compose 不会去镜像仓库拉取。 |
| 重启后密码不对 | 检查数据目录或数据卷是否沿用原来的位置。启动参数不会重置已有密码。 |
| 打不开管理后台 | 在服务器上执行 `curl -fsS http://127.0.0.1:27863/api/status`。初始化后响应中包含 `"setup":false`。 |
| 输入框没有文字 | 检查焦点和权限。目标改变时使用复制按钮。Mac 版微信有时只提供窗口信息，手动粘贴前请确认聊天对象和输入内容。 |

## 开发与测试

服务端使用 Go 1.27.5，内嵌 React 管理后台。准备 Node.js 22.13 以上、npm 和 Make。运行 `make server` 后用 `./build/say-it-server -data .runtime/data` 启动。`make test` 运行离线测试，`cd web && npm run test:ui` 使用 Chrome 检查界面。

桌面构建需要 Python 3、Rust 和[固定版本的 TinyASR 模型](https://github.com/dkaraush/tinyasr/tree/82df8aaa266baacd80f54f80459028dd24e55b31)。macOS 使用 macOS 26 SDK 和 `make check-mac`，Windows 使用 WinUI 3、.NET 8 和 MSVC，通过 Gitea Actions 构建。在 Mac 上用 `make icons` 将[主图标](assets/SayIt.svg)和[小号图标](assets/SayIt-small.svg)导出为 PNG、ICNS 和 ICO。另见 [Codex CLI 声明](scripts/codex/NOTICE)与[语音测试](docs/zh/design/speech-checks.md)。

## 设计文档

- [单人自托管服务与模型配置](docs/zh/design/server.md)
- [桌面听写与语音编辑](docs/zh/design/dictation.md)
- [个人词典与 Agent 分批复核](docs/zh/design/vocabulary.md)
- [写作风格、输出格式与多设备同步](docs/zh/design/writing-preferences.md)
- [文档索引](docs/zh/README.md)
- [协作、双仓推送与发版规则](AGENTS.md)

[GitHub](https://github.com/Uniseem/say-it) 和 [Gitea](https://gitea.anylocate.cc/Uniseem/say-it) 同步维护同一份源码。
