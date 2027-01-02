# 使用编译后的应用验证语音输入

[English](../../design/speech-checks.md) · 简体中文

## 运行方式

`make speechcheck` 编译 macOS 应用、内置管理后台的独立服务端、macOS 语音合成工具和 Go 测试程序。每个并发任务分别启动一个监听本机随机端口的服务端和一个桌面进程。每个实例一次只处理一段录音。测试程序通过管理后台使用的 HTTP 接口设置随机密码、登录、配置模型和同步设置。

桌面应用的 `--replay-stdin` 模式通过私有管道接收 16 kHz 单声道 PCM16，使用 Swift 客户端的本地预览库、WebSocket 传输和恢复逻辑。测试直接读取流式事件，跳过文字修订动画。测试程序提供模拟选区，在粘贴前核对结果。实时组按原速送音并使用 WebSocket 识别。文件组直接走文件兜底。两次主动断流则在录音期间切断真实的 WebSocket 连接。

这些测试没有覆盖实体麦克风、全局快捷键、系统焦点检测、权限、第三方编辑器或动画帧率。并发测试下的耗时不能直接代表单人使用时的延迟。

## 复测

先按[桌面端说明](../../../README.zh-CN.md)安装构建工具。词典复核需要 Codex CLI。允许访问所选模型服务，通过 `SAYIT_LIVE_KEY` 提供百炼合成与识别密钥，通过 `SAYIT_DEEPSEEK_KEY` 提供 [DeepSeek Flash](https://api-docs.deepseek.com/quick_start/pricing/) 密钥。两者分别配置。Chat Completions 关闭思考，Codex 会话使用同一模型的 Responses API，推理强度设为 `none`。

也可以显式传入 `-bailian`，使用[百炼托管的 DeepSeek V4.1 Flash 1214](https://help.aliyun.com/zh/model-studio/deepseek-v4-1-flash)。此时只需 `SAYIT_LIVE_KEY`，测试实例将这个密钥用于百炼的语音与文字服务。程序不会自动更换模型或服务商。

前两条命令只构建程序和统计样本，不调用计费模型。带 `-out` 的运行会产生模型费用。建议先小批量验证。

```sh
make speechcheck
build/speechcheck
mkdir -p .runtime/checks
build/speechcheck -workers 2 -limit 16 -out .runtime/checks/speech.jsonl
build/speechcheck -audit .runtime/checks/speech.jsonl
```

继续主批次时使用原输出路径，已记录的编号会被跳过，包含失败样本。修复后使用新文件复测，`-match` 可以筛选样本编号。主批次、`local` 与 `challenges` 均可续跑，其他专项测试需要空记录文件。加上 `-tail-ms 350` 可在每段末尾增加 350 毫秒静音作对照。用 `-audit` 搭配 `-csv` 导出合成原文、选区、本地预览、云端识别和成稿。加上 `-flagged` 只导出需复核的样本。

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

## 仅验证本地预览

构建完成后，`local` 仅使用 macOS 内置音色与桌面端的 TinyASR。它按 50 毫秒一帧送入音频，无需密钥，也不启动服务端。搭配 `-supplement` 可补上主批次尚未运行的样本。若编号重复，保留主批次的原结果，包括失败记录。汇总中的 `LocalPreviews` 表示有非空本地预览的条数，`Results` 和 `Passed` 只统计云端成稿和通过断言的条数。

```sh
build/speechcheck -suite local -workers 4 -out .runtime/checks/local.jsonl
build/speechcheck -audit .runtime/checks/speech.jsonl -supplement .runtime/checks/local.jsonl
```

## 如何解读

主批次包含 81 条手写语句和 48 组场景，每组 22 类，每类 10 种变体。覆盖书面语、口语、停顿、连续改口、口述指令、中英混排、翻译、选区修改、格式、专名与数字。合成使用六个百炼音色和三个 macOS 音色，组合不同语速、增益、低强度噪声和静音间隔。执行前检查测试文本是否重复，执行时另按输入 PCM 的 SHA-256 摘要核对音频是否重复。

主批次的 `-audit` 按模型、路径、音色、场景和时长统计生成数量、返回成稿数量、需要复核的断言及耗时。通过只代表命中了指定关键信息或未出现禁止的残留，不能据此计算通用识别准确率。需对照 ASR 原文和整理结果检查异常。重新合成的内容可能有发音差异，重跑应单独统计。合成最多尝试三次，传输、服务或程序报错时最多重试一次。每个编号只记录最终一次结果。收到模型服务的 402 响应或连续 12 条程序错误后，主批次暂停。日志仅含合成文本、时间、状态和音频摘要，应用不保留录音。

| 专项 | 检查内容 |
| --- | --- |
| `challenges` | 56 条语句分别走实时与文件识别。核对口述指令、选区操作、改口、否定、专名和多语言内容。 |
| `revisions` | 两句话间隔 2.3 秒，检查前文改口、独立事实、原样保留的请求和强调。 |
| `evidence` | 先提交 205 条手动词条，再复制一次、应用十次修改。核对压缩、单次纠正两个词和禁用词状态。 |
| `agent` | 预填 200 条词典，确认 30 次语音修改。在第 9、10、19、20、29、30 次核对队列和词典。切换产品不能被误学为拼写纠正，重复纠正只增加计数。 |
| `boundaries` | 连续发言、最长五秒的段间停顿、长静音、低音量、高增益、跨文件边界的发言、纯静音、单次脉冲、残缺采样、取消、风格切换和中途断流。 |
| `maximum` | 五分钟音频分别走实时识别和文件兜底，验证各段关键词。多一个 16 位采样点即拒绝。 |
| `short` | 60 条极短语音分别测试原音文件、前后补静音文件及原音实时识别，逐条核对失败原因。 |

## 真人录音

可选的真人录音测试流式读取 [Google FLEURS](https://huggingface.co/datasets/google/fleurs/tree/70bb2e84b976b7e960aa89f1c648e09c59f894dd) 测试集，许可为 [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/)。程序将 WAV 转为 PCM 后发送给配置的模型，仅记录样本编号、摘要、时长、状态和错误数量。下载流量可能较大。

```sh
build/speechcheck -suite fleurs-zh -limit 64 -out .runtime/checks/zh.jsonl
build/speechcheck -suite fleurs-en -limit 64 -out .runtime/checks/en.jsonl
build/speechcheck -suite fleurs-zh -audit .runtime/checks/zh.jsonl
build/speechcheck -suite fleurs-en -audit .runtime/checks/en.jsonl
```

按压缩包原顺序选取参考文本不重复的录音。转为小写并去除标点后，普通话按字符、英语按单词计算编辑距离，以总编辑次数除以总参考单位数。整理后的文字可能因为合理润色而偏离原文。小样本结果不能代表对话、方言和嘈杂场景的表现。

## 2027 年 1 月 2 日实测

测试使用编译后的 macOS 应用，分批运行，期间调整了提示词和错误处理。主批次的 10,641 条脚本互不重复，输入 PCM 摘要也互不重复。共 23.74 小时音频通过编译后的桌面应用，每段均产生非空本地预览。专项测试和复测单独统计。

| 主批次路径 | 输入数 | 云端成稿 | 通过内容检查 |
| --- | ---: | ---: | ---: |
| 实时 | 1,700 | 1,693 | 1,682 |
| 文件 | 6,261 | 6,236 | 6,191 |
| 仅本地预览 | 2,680 | — | — |
| 合计 | 10,641 | 7,929 | 7,873 |

7,961 条云端测试中，56 条返回了成稿但没有通过检查，常见问题涉及地名、英文产品名和同音词。另有一条极短语音没有返回文字。DeepSeek 直连返回 HTTP 402 时有 12 条中断，改用百炼的 Flash 1214 单独复测，这 12 条全部通过。之后百炼返回欠费，另有 19 条录音未完成。本地预览继续独立运行。原始统计保留所有失败记录。后续在百炼上重跑完整指令集与五分钟测试时服务已中断，下文成功的结果均来自已完成的批次。

在成功且未触发兜底的实时会话中，从程序总耗时扣除录音时长后，中位数为 1.29 秒，95 分位为 3.14 秒。这一指标包含并发负载下的进程调度时间，不含粘贴。

- **意图与改口**　调整提示词后，首批 48 条指令与编辑脚本在两条路径上均通过检查。后增的 8 条专名对照使用实验提示词单独运行。两个服务商上的 12 组分段修订均产生中间稿并通过检查。较长录音停顿 5 秒时仍有一次保留了旧预算，收紧后的边界检查捕获了这个问题。另有 14 项边界测试因服务中断未完成。
- **极短语音**　60 条短句中，原音文件通过 52 条，补静音文件通过 47 条，实时通过 47 条。实时测试遇到意外转文件兜底也会标记异常。默认不补静音。
- **时长与恢复**　五分钟音频走两条路径均保留了各段关键词。实时识别产生 186 次 ASR 更新和 6 次中间修订。超出一个采样点时客户端拒绝处理。较早一轮边界测试中，两次主动断流都完成了恢复。
- **词典**　两个服务商均通过 Codex CLI 的 30 次选区修改队列测试及单独的复制、多词纠错测试。更换产品没有写入词典，再次纠正同一词条增加了计数，禁用的手动词条在压缩后仍保持禁用。
- **FLEURS**　64 段普通话包含 2,244 个参考字符。本地、云端 ASR 和整理后的字错率分别为 9.71%、1.52% 和 1.52%。64 段英语包含 1,356 个参考词，词错率依次为 7.89%、6.12% 和 5.83%。
