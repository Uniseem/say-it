# 单人自托管服务与模型配置

[English](../../design/server.md) · 简体中文

一个自托管实例只服务一位用户，可连接多台 Mac 和 Windows 电脑。Web 管理后台与桌面端共用登录密码、同步设置、个人词典和历史记录。无需用户名、注册、团队角色或独立管理员账号。

## 首次连接

1. 首次登录 Web 后台时，用户设置并确认实例密码。即使同时打开两个初始化页面，也只允许一次设置成功。对公网开放前应先完成初始化。
2. 在 Web 后台手动接入一个 ASR 和一个 LLM。两项都要配置，页面分别提供连通性测试和能力检查。
3. 桌面登录页只填服务端地址和密码。在 Web 后台或桌面首次引导中指定主语言，再选择麦克风和快捷键，完成一次[听写测试](dictation.md)。

模型凭据只保存在服务端。服务端保存密码校验值，登录会话可以撤销。密码不得出现在 URL、日志或设置同步数据里。桌面端无需填写模型密钥。

### 地址兼容

去除首尾空白，将主机与端口之间的全角冒号转换为半角，再按 URL 解析。保留显式端口和反向代理路径前缀，拼接接口路径前移除末尾斜杠。WebSocket 连接使用与 HTTP 或 HTTPS 对应的协议。

| 用户输入 | 解析结果 |
| --- | --- |
| `https://say.example.org/` | `https://say.example.org` |
| `https://say.example.org:8443/voice/` | `https://say.example.org:8443/voice` |
| `http://192.168.1.20:8080/` | `http://192.168.1.20:8080` |
| `say.example.org:9443` | 优先尝试 HTTPS，保留端口 9443 |
| `192.168.1.20：8080` | 优先尝试 HTTPS，保留端口 8080，需要时提供明确的 HTTP 选项 |
| `https://[2001:db8::1]:8443/` | `https://[2001:db8::1]:8443` |

省略协议时先用不带凭据的请求探测 HTTPS。支持显式 HTTP，发送密码或正文前展示解析后的地址并提示明文传输风险。禁止静默降级或忽略证书错误。在不可信网络上建议使用 HTTPS，[由 TLS 保护传输中的凭据和会话数据](https://cheatsheetseries.owasp.org/cheatsheets/REST_Security_Cheat_Sheet.html)。遇到地址内嵌凭据、不支持的协议、无效端口或含义不清的路径时，提示具体修正方法。

## Web 管理后台

| 页面 | 操作 |
| --- | --- |
| 模型 | 配置服务商或协议、接口地址、模型 ID、必要的凭据及可选的业务空间和地域，测试并保存 |
| 语言与写作 | 指定主语言，维护自定义风格和全局偏好，支持[双向同步](writing-preferences.md) |
| 个人词典 | 管理词条，查看[200 条容量上限](vocabulary.md) |
| 历史 | 搜索、筛选、对比、复制、重新整理、导出和删除留存的文本 |
| 实例 | 修改密码、撤销设备会话和设置文本保留期 |

只提供两个模型配置。桌面端自带 TinyASR 预览能力。ASR 只接收音频和必要的传输参数。听写整理、选区编辑和词典 Agent 共用同一个 LLM，使用非思考模式。分别检测流式输出、取消和工具调用能力。缺少工具调用能力时提示后台学习不可用，普通输入仍可使用。禁止自动切换服务商或模型，用户重试仍调用当前配置。

## 阿里云百炼适配

[百炼模型上架与更新记录](https://help.aliyun.com/zh/model-studio/newly-released-models)在 2026-12-30 列出了两种 Qwen-Audio-4 ASR。两者在同一个 ASR 配置中二选一。实时听写推荐流式版。

| 模型 | 输入与输出 | 适用场景 |
| --- | --- | --- |
| [`qwen-audio-4-asr-streaming`](https://help.aliyun.com/zh/model-studio/real-time-speech-recognition-user-guide) | WebSocket 持续发送二进制音频，边说边返回可修订的中间文本和句末定稿。官方时长栏未列出具体上限。 | 优先用于 5 分钟录音，需在配置的地域实测连续录音。 |
| [`qwen-audio-4-asr`](https://help.aliyun.com/zh/model-studio/non-realtime-speech-recognition-user-guide) | 单次提交一段完整录音，最长 5 分钟。URL 文件上限 2 GB，Base64 请求体上限 10 MB。上传完成后可通过 SSE 流式返回文字。 | 仅用于文件模式。禁止为了调用接口而持久化音频或公开录音链接。 |

5 分钟单声道、16 kHz、16 位 PCM 音频占 9,600,000 字节，Base64 编码后已达 12,800,000 字节，还没计算 JSON 开销。文件模式要在内存中压缩或按停顿分段，同时满足时长和大小限制，不能假设一次 Base64 请求能装下整段音频。

### 流式接口适配

1. 建立 [WebSocket 连接](https://help.aliyun.com/zh/model-studio/qwen-audio-asr-streaming-websocket-api)，发送 `run-task`，等待 `task-started`。这段时间采集的音频先在内存中缓存。按 16 kHz 单声道 PCM 发送二进制音频帧，初步以 100 毫秒为一帧测试。
2. 沿用[自动语言识别](https://help.aliyun.com/zh/model-studio/qwen-audio-asr-streaming-client-events)。中文和英语均支持中间结果。不传语言提示、词典或上下文，不启用内置润色。词典和写作要求只由编辑 LLM 处理。
3. 按任务 ID 和 `sentence_id` 对应[服务端事件](https://help.aliyun.com/zh/model-studio/qwen-audio-asr-streaming-server-events)。忽略心跳，使用 `payload.output.sentence.text` 原位更新临时文字。`sentence_end=true` 表示该句定稿，可交给 LLM 整理，录音继续。
4. 正常结束时发送 `finish-task`，接收剩余结果并等待 `task-finished`。用户[手动插入本地结果](dictation.md)时立即中断识别流和 LLM 任务。关闭连接不代表外部服务已确认停止计算。
5. 网络中断时按[百炼恢复建议](https://help.aliyun.com/zh/model-studio/speech-recognition-best-practices)重新建立任务，只重放内存里未确认的音频，按原始音频位置合并去重。

### 接入验收

在实际配置的服务上测试连续录音 5 分钟、同一句中英混说、词中断网，以及云端即将返回时手动插入本地结果。核对尾句标点、句序、取消行为和单次上屏。上述项目需接入已授权的服务后实测。
