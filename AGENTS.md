# AGENTS.md

These rules apply throughout `Uniseem/say-it`. Put module-specific commands and constraints in the nearest module's `AGENTS.md`.

## Project context

Start with the [README](README.md) and [documentation index](docs/README.md). Read only the specifications, designs, decisions and active plans relevant to the task. Use Go for the server. Build the macOS client in Swift with SwiftUI and AppKit under `native/macos/`. Build the Windows client in C# with WinUI 3 and Win32 under `native/windows/`. Keep both desktop runtimes independent of Go. Keep the React console under `web/`. Run `make test` for the console, vet and offline Go tests. See the README for native builds and optional metered tests.

## Language and documentation

- Write code comments, docstrings, diagnostics, commit messages and agent instructions in English. Localize user-facing text where required.
- Treat `README.md` and English documents under `docs/` as authoritative. During development and review, consult the English originals. Access Chinese copies only to synchronize them or when explicitly requested.
- Update `README.zh-CN.md` and `docs/zh/<same-relative-path>` in the same change as their English originals. Keep `docs/plans/` English-only.
- When a plan is complete, record lasting requirements and decisions in the relevant spec, design or ADR. Move the plan from `docs/plans/active/` to `docs/plans/archive/`. Consult archived plans only for historical questions.
- Use Mermaid when a diagram makes ownership, data flow or a lifecycle easier to follow.

## Writing skills

Before writing or reviewing prose, load and apply `dsh-prose-standard` and `dsh-trim-cot-leakage`. This includes Markdown, comments, docstrings, prompts and diagnostics. Check the active skill registry or `.agents/skills/`. Restore missing skills from [skills-lock.json](skills-lock.json) with `npx -y skills install`. If the lockfile is unavailable, install both from the upstream project.

```sh
npx -y skills add deepseek-ai/deepseek-harness -p --skill dsh-prose-standard dsh-trim-cot-leakage -y
```

## Development and checks

- Keep changes focused. Cover behavior changes with deterministic tests and isolate external services behind test doubles.
- Keep credentials, real environment files and private data out of commits, logs and examples.
- Review the staged diff and run `git diff --cached --check` before committing. Check relative links and translation pairs for documentation changes. Run the relevant build and tests when available.
- Use English Conventional Commits such as `docs: describe the release process`.

## GitHub and Gitea

Maintain two independent public repositories with the same default branch (`main`), branch tips and release tags. Both remotes require an explicit push. There is no automatic mirror.

| Remote | HTTPS URL |
| --- | --- |
| `origin` | `https://github.com/Uniseem/say-it.git` |
| `gitea` | `https://gitea.anylocate.cc/Uniseem/say-it.git` |

Direct pushes to `main` are allowed during early development. After cloning from GitHub, add the second remote with `git remote add gitea https://gitea.anylocate.cc/Uniseem/say-it.git` if missing.

1. Check `git remote -v` and the current branch. Run `git fetch origin` and `git fetch gitea`. Compare both remote branch tips with local `HEAD` before pushing.
2. Rebase unpublished work onto the latest shared history. If the remotes disagree, inspect the commits and preserve both histories. Stop on unresolved divergence. Never force-push or overwrite a tag.
3. Push the same commit to both remotes. Verify that both live branch tips equal the local commit.

```sh
git push origin HEAD
git push gitea HEAD
git rev-parse HEAD
git ls-remote origin "refs/heads/$(git branch --show-current)"
git ls-remote gitea "refs/heads/$(git branch --show-current)"
```

If only one push succeeds, fetch again and retry the missing push once it is safe. Report any remaining mismatch with the affected remote and commit IDs. Push each release tag explicitly to both remotes and verify that both tags resolve to the intended commit.

## Releases

- Build and package macOS releases locally on the maintainer's Mac, including signing and notarization when needed. Keep every macOS release step out of CI/CD.
- Build and package other platforms with Gitea Actions in [Uniseem/say-it](https://gitea.anylocate.cc/Uniseem/say-it). Put workflows in `.gitea/workflows/`. Enable Actions and arrange runner access only when a build is needed. Never run untrusted pull requests on host or image-building runners.
- Before pushing a release tag, check workflow triggers on both hosts. Avoid duplicate builds from manual and tag triggers.
- Use GitHub Releases for distribution only. Download the Gitea artifacts, collect any local macOS packages, verify the commit, version, architecture and checksums, then upload the original files unchanged. Never rebuild or repackage them in GitHub Actions.
- The Linux workflow builds a Docker image from the verified server archive on the dedicated image runner. Include `Say-It-Docker-linux-amd64.tar.gz`, `compose.yaml` and `Say-It-Setup.html` in the release and in `SHA256SUMS`. Keep the Compose image tag, installer links and packaged versions in sync. Do not publish the image to a registry.
