# Documentation index

English · [简体中文](zh/README.md)

See the [project overview](../README.md) for repository status and [AGENTS.md](../AGENTS.md) for contribution and release rules.

## Product design

- [Desktop dictation and voice editing](design/dictation.md) covers selection-based mode switching, streaming, recovery, safe replacement and text history.
- [Personal dictionary and full agent review](design/vocabulary.md) covers full dictionary injection into LLM requests, review of explicit corrections and the 200-entry limit.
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
