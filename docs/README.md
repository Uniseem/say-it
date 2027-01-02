# Documentation index

English · [简体中文](zh/README.md)

See the [project overview](../README.md) for repository status and [AGENTS.md](../AGENTS.md) for contribution and release rules.

## Deployment

- [Server installation](design/deployment.md) covers Docker Compose, the standalone CLI, first login and upgrades.

## Product design

- [Single-user server and model setup](design/server.md) covers first login, address handling, the Web console and Qwen speech recognition.
- [Qwen integration measurements](design/qwen-validation.md) covers synthesized dialogue, interrupted streams, file recovery and long recordings.
- [Speech checks](design/speech-checks.md) describes the executable test runner, fixture coverage, metrics and limits.
- [Desktop dictation and voice editing](design/dictation.md) covers mode selection, sending selected text to the server, streaming, recovery and safe replacement.
- [Personal dictionary and batch review](design/vocabulary.md) covers the 10-edit trigger, what the agent can see, and the 200-entry limit.
- [Writing styles, output formats and sync](design/writing-preferences.md) covers live switching, global preferences, conflict resolution and version history.

## Where to add documents

Create directories as needed and link each new document from this index.

| Directory | Contents |
| --- | --- |
| `specs/` | Goals, requirements and user-visible behavior |
| `design/` | Architecture, interfaces and deployment |
| `adr/` | Architecture decisions, alternatives and consequences |
| `plans/active/` | Work in progress, in English only |
| `plans/archive/` | Completed plans, for historical reference only |
