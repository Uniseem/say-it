# 文档索引

[English](../README.md) · 简体中文

项目现状见[项目概览](../../README.zh-CN.md)，协作与发版规则见 [AGENTS.md](../../AGENTS.md)。

## 部署

- [安装服务端](design/deployment.md)介绍 Docker Compose、命令行、首次登录和升级。

## 产品设计

- [单人自托管服务与模型配置](design/server.md)介绍首次登录、地址兼容、Web 后台与千问语音识别适配。
- [千问接口验证记录](design/qwen-validation.md)记录合成对话、实时断流、文件恢复和长录音压力测试。
- [语音测试说明](design/speech-checks.md)介绍编译版测试程序、样本覆盖、指标和局限。
- [桌面听写与语音编辑](design/dictation.md)介绍模式切换、选区原文上传、流式处理、中断恢复与安全替换。
- [个人词典与 Agent 分批复核](design/vocabulary.md)介绍每 10 次编辑的触发规则、Agent 可见范围、明确纠错的收录条件和 200 条上限。
- [写作风格、输出格式与多设备同步](design/writing-preferences.md)介绍录音中切换、全局偏好、冲突处理和版本历史。

## 文档归档位置

下表中的路径相对于 `docs/`。按需创建目录，新增文档时在索引中补充链接。

| 目录 | 内容 |
| --- | --- |
| `specs/` | 项目目标、需求和用户可见的行为 |
| `design/` | 架构、接口和部署方式 |
| `adr/` | 架构决策、备选方案和影响 |
| `plans/active/` | 进行中的计划，仅保留英文版 |
| `plans/archive/` | 已完成的计划，仅供查阅历史 |
