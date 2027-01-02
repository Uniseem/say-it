# say-it

[English](README.md)  简体中文

Say It 是面向 macOS 和 Windows 的开源语音输入应用。同一快捷键既能在光标处听写，也能用语音修改选中文字。macOS 客户端使用 SwiftUI 和 AppKit，Windows 客户端使用 C#、WinUI 3 和 Win32。两端均在本地运行 TinyASR 预览。桌面端直连两个模型。可选的 Go 服务端内置 React 管理后台，负责同步设置、保存文字和运行词典复核。千问 Qwen-Audio-4 负责转录，另一个语言模型负责整理文字或按口述指令修改选区。

首次启动可选**本地模式**或**在线服务**。本地模式只需填写阿里云百炼和 DeepSeek 两个密钥，无需部署 Say It 服务。macOS 用钥匙串保存配置，Windows 用当前用户的 DPAPI 加密。重启后可直接使用本地模式。在线服务用地址和密码登录，提供跨设备同步与文字历史。两种模式都需要联网，桌面端直接把音频发给百炼，把转录和选区发给 DeepSeek。

百炼密钥、实时识别模型和文件识别模型必填，默认模型分别为 `qwen-audio-4-asr-streaming` 和 `qwen-audio-4-asr`。本地高级设置和 Web 后台都能修改模型名、百炼实时与文件端点、DeepSeek 模型名及 API 地址。识别端点留空时按地域和工作空间确定。自定义端点需支持相应协议。修改接收密钥的地址后，请重新填写对应密钥。

## 安装服务端

查看[安装教程](docs/zh/design/deployment.md)，或从 [GitHub 发行页](https://github.com/Uniseem/say-it/releases/latest)下载并打开 **Say-It-Setup.html**。向导可生成 Docker Compose 和 Linux 命令行安装命令，默认监听 `127.0.0.1:27863`。Docker 用户请下载同一版的镜像压缩包和 `compose.yaml`，先运行 `docker load` 导入镜像，再启动 Compose。使用本地模式无需部署服务。

## 运行开发版

安装 Go 1.27.5、Node.js 22.13 或更高版本、npm 和 Make。在仓库根目录执行以下命令。

```sh
make server
./build/say-it-server -data .runtime/data
```

打开[本机管理后台](http://127.0.0.1:27863)，在开放外部访问前设好实例密码。为两个 ASR 接口配置同一份百炼密钥，再填写一个 DeepSeek Chat Completions 接口地址、模型名和密钥。测试连接使用合成请求，可能产生费用。桌面端只需要服务地址和密码。

服务默认只监听本机。可通过 `-listen`、`-cert` 和 `-key` 启用 HTTPS，也可以用 TLS 反向代理转发 HTTP。请保护数据目录和备份。SQLite 中明文保存模型密钥，登录密码只保存 bcrypt 校验值。文本历史包含选区、口述指令和整理结果，默认保留七天。应用只在内存中缓存音频。外部模型服务会收到推理所需的数据，留存方式取决于服务商。

## 桌面端

macOS 请打开 DMG，把 Say It 拖到「应用程序」，然后从该目录打开。更新时先退出旧版，再替换应用。Windows 使用 `Say-It-Windows-x64-Setup.exe` 安装到当前用户目录，安装程序会创建开始菜单快捷方式和卸载入口。ZIP 为便携版，解压不会创建快捷方式。

录入快捷键时，单独按 F1 到 F20，或按住修饰键再按主键。Mac 上可直接从列表选择功能键。若键盘默认调节音量或亮度，使用功能键时同时按住 Fn。按 Esc 取消，录音和粘贴须选择不同的快捷键。

构建桌面端需要 Python 3、Rust、Cargo 和平台原生工具。两端均无需安装 Go。构建脚本会下载[固定版本的 TinyASR 源码和模型](https://github.com/dkaraush/tinyasr/tree/82df8aaa266baacd80f54f80459028dd24e55b31)，核对 Git 对象 ID 并编译动态库。随附的本地模型覆盖简体中文、繁体中文、英语、俄语和乌克兰语。

[应用图标](assets/SayIt.svg)和[小尺寸图标](assets/SayIt-small.svg)的源文件为 SVG。在 macOS 上运行 `make icons` 可重新生成两端和管理后台使用的 ICNS、多尺寸 ICO 和 PNG。

- **macOS** 在本机安装 macOS 26 SDK 和 Xcode 命令行工具，执行 `make mac`。应用支持 macOS 13 及以上版本。打开 `build/Say It.app`。开发版使用本机临时签名。
- **Windows** 在 Gitea Actions 中选择 `main` 分支，手动运行 **Windows desktop**。`nl-windows` 执行器使用 .NET 8、Windows App SDK、Rust MSVC 和 Visual Studio C++ 工具生成 x64 应用。完整解压 `Say-It-Windows-x64.zip` 后运行 `sayit.exe`，保留同目录的动态库和 `models` 文件夹。

选择本地模式或登录后，选择麦克风和快捷键，授权并启用录音。默认按住 Shift+W 说话。启用快捷键后，前台应用不会收到这组按键中的 W。需要用 Shift 输入大写 W 时，请换用其他组合。登录或进入本地模式后自动恢复监听，手动暂停的状态也会保留。关闭按住模式后按一次开始、再按一次结束。Esc 取消。先选中文字再说话即可修改选区。悬浮窗流式更新，成稿后一次粘贴。插入前目标变化时可手动复制。已粘贴但无法确认时，成稿留在剪贴板中，提示 0.8 秒后消失。Mac 版微信可能只提供窗口信息，请先核对聊天对象和输入内容，避免重复粘贴。只有普通听写在云端延迟或失败时提供手动插入本地结果的按钮。

单次录音最长五分钟。实时流中断后，桌面端继续在内存保留整段音频，结束后重新上传。桌面端在低音量处切分，每段 FLAC 最长 50 秒。长段被拒收或返回不完整时，可以把失败段再切短重试一次。详见[接口实测与限制](docs/zh/design/qwen-validation.md)。

## 词典复核和测试

三个发行包都内置 [Codex CLI](scripts/codex/NOTICE) 0.180.0。本地模式由桌面端运行，在线模式由服务端运行。每 10 次确认替换的选区修改触发一次独立复核，只把这批选区、口述和结果交给配置的 DeepSeek。普通听写和仅复制的结果不参与。本地待复核文字加密保存在本机，复核成功后移除，超过 7 天的记录不再使用。修改文字模型端点会清空待复核队列。接口需支持 Responses 工具调用，复核失败时可继续听写。开发版服务端可从 PATH 加载 Codex CLI。

新实例默认使用 [DeepSeek Flash](https://api-docs.deepseek.com/quick_start/pricing/)，文字整理和 Codex 复核均关闭思考。已保存的模型配置保持不变。 新设备默认使用正式风格，也可选择自然、简洁或文言文。

在本机 Mac 上运行 `make check-mac`，通过回环 WebSocket 服务验证编译后的 Swift 应用。Windows 工作流在打包前运行 `sayit.exe --verify-offline`。

执行 `make test` 编译并运行离线测试程序，同时构建管理后台。通过编译后的 macOS 客户端和服务端进行计费测试、复现语音场景以及验证词典复核队列，详见[语音测试说明](docs/zh/design/speech-checks.md)。

## 设计文档

- [单人自托管服务与模型配置](docs/zh/design/server.md)
- [桌面听写与语音编辑](docs/zh/design/dictation.md)
- [个人词典与 Agent 分批复核](docs/zh/design/vocabulary.md)
- [写作风格、输出格式与多设备同步](docs/zh/design/writing-preferences.md)
- [文档索引](docs/zh/README.md)
- [协作、双仓推送与发版规则](AGENTS.md)

[GitHub](https://github.com/Uniseem/say-it) 和 [Gitea](https://gitea.anylocate.cc/Uniseem/say-it) 同步维护同一份源码。
