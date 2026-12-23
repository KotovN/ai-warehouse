# ai-warehouse

**Make every team's AI setup shared and self-updating.** One git repo holds the team's skills, rules, knowledgebase docs, MCP servers, CLI tools, custom IDE definitions, and hooks; `aiw` (`aiwarehouse`) distributes them into every member's AI tools and syncs local improvements back via pull requests.

## Quick start

```bash
go install github.com/KotovN/ai-warehouse/cmd/aiwarehouse@latest   # or download `aiw` from Releases
```

**Admin:** create a git repo, add resources, push:

```text
warehouse.yaml            # team config: name, reviewers, autoPull, docsDir
skills/<name>/SKILL.md    # agent skills
rules/*.md                # team conventions
docs/**                   # shared knowledgebase docs (synced to ~/.ai-warehouse/docs/ by default, or .ai-docs/ with --project)
mcp/mcp.yaml              # shared MCP servers
clis/clis.yaml            # team CLI tools (check, url, per-OS install/uninstall commands)
tools/<id>.yaml           # optional custom IDE/tool specs (or preset overrides)
hooks/hooks.yaml          # lifecycle hooks
```

Example `mcp/mcp.yaml`:

```yaml
servers:
  fs:
    command: npx
    args: ["-y", "@modelcontextprotocol/server-filesystem"]
  search:
    url: https://mcp.example.com/sse
```

Example `clis/clis.yaml` (supports a single string or per-OS `windows`/`darwin`/`linux` map for both `install` and optional `uninstall`, plus `url`):

```yaml
clis:
  gh:
    check: gh --version
    url: https://cli.github.com/
    install:
      windows: winget install --id GitHub.cli -e
      darwin: brew install gh
      linux: sudo apt install gh
    uninstall:
      windows: winget uninstall --id GitHub.cli
      darwin: brew uninstall gh
  hex:
    check: hex --version
    url: https://hex.pm/docs/usage
    install: mix local.hex --force
    uninstall: mix archive.uninstall hex --force
```

**Members:** attach the warehouse once for your whole machine (user-wide by default), or pass `--project` (`-p`) inside a specific repository:

```bash
aiw init https://github.com/your-org/your-repo                          # user-wide sync (default)
aiw init https://github.com/your-org/your-repo --tools cursor,antigravity
aiw init https://github.com/your-org/your-repo --project                # repo-specific sync only
```

This clones the hub into `~/.ai-warehouse/projects/<slug>/team-repo` (business repos stay clean), installs skills/rules/docs/MCP into the tools you chose, prunes resources deleted from the hub on subsequent pulls, and injects a session-start hook (`aiw pull --quiet`) when supported and `autoPull` is enabled. If a directory has a `--project` install, commands inside that repo target the repo-specific config; everywhere else falls back to your user-wide install.

## Supported tools (declarative `ToolSpec`)

All tools are driven by declarative YAML specs rather than hardcoded IDE adapters. Six built-in presets are embedded:

| Tool | Skills | Rules | MCP | Session hooks |
|---|---|---|---|---|
| **Cursor** (`cursor`) | `.cursor/skills/` | `.cursor/rules/*.mdc` | `.cursor/mcp.json` | ✅ `hooks.json` |
| **Codex** (`codex`) | `.codex/skills/` | `AGENTS.md` block | `.codex/config.toml` | ✅ `hooks.json` |
| **VS Code / Copilot** (`vscode`) | — | `.github/copilot-instructions.md` block | `.vscode/mcp.json` | — (manual `aiw pull`) |
| **OpenCode** (`opencode`) | `.opencode/skills/` | `AGENTS.md` block | `opencode.json` | — (manual `aiw pull`) |
| **Claude Code** (`claude`) | `.claude/skills/` | `CLAUDE.md` block | `.mcp.json` | ✅ `.claude/settings.json` |
| **Antigravity** (`antigravity`) | `.agents/skills/` | `.agents/rules/*.md` | `.agents/mcp_config.json` | ✅ `.agents/hooks.json` |

### Adding any other IDE without code changes

Drop a YAML spec into `<hub-repo>/tools/<id>.yaml` (shared with the whole team) or `~/.ai-warehouse/tools/<id>.yaml` (machine-local):

```yaml
id: windsurf
agentEnv:
  - WINDSURF_AGENT       # optional env var(s) that trigger non-interactive agent mode
detect:
  - .windsurf
  - ~/.codeium/windsurf
project:
  skills: .windsurf/skills
  rules:
    mode: dir            # "dir" (one file per rule) or "block" (managed markdown block)
    path: .windsurf/rules
    ext: .md
  mcp:
    path: .windsurf/mcp.json
    format: json-standard # json-standard | json-opencode | toml
    key: mcpServers
```

Any tool spec that declares a `skills` directory automatically receives the built-in `ai-warehouse` skill on `aiw init` / `aiw pull` as well — no extra configuration required.

## Agent-Native Usage

`aiw` is designed to be operated directly by AI coding agents as well as humans:

1. **Auto-installed `ai-warehouse` skill:** Every `aiw init` and `aiw pull` automatically installs a built-in `ai-warehouse` skill (`SKILL.md`) into every active tool that supports skills (Cursor, Codex, OpenCode, Claude Code, Antigravity, and any custom `tools/<id>.yaml` IDE). Your agent immediately knows what `aiw` does and how to run `pull`, `status`, `list`, `push`, `cli`, `ignore`, `doctor`, and `uninstall` on your behalf.
   - Unmodified built-in skill files are automatically excluded from `aiw status` and `aiw push`.
   - Teams can override it by committing their own `skills/ai-warehouse/SKILL.md` in the hub repo, or opt out locally via `aiw ignore add skill:ai-warehouse`.
2. **Global `--json` output across all commands:** Pass `--json` to any command (`aiw status --json`, `aiw pull --json`, `aiw list --json`, `aiw push --dry-run --json`, `aiw cli list --json`, `aiw doctor --json`, etc.) for structured machine-readable output with actionable `hints`.
3. **Zero-hang non-interactive safety:** Pass `--non-interactive` (implied by `--json`), or run inside recognized agent/CI environments (`CLAUDECODE`, `CURSOR_AGENT`, `CODEX_SANDBOX`, `ANTIGRAVITY_AGENT`, `OPENCODE_AGENT`, `AIDER`, `CI`, `GITHUB_ACTIONS`, `AIW_NON_INTERACTIVE`, plus any `agentEnv` declared in custom `tools/<id>.yaml` specs), and `aiw` will never block waiting for `stdin` prompts.

## Shared Knowledgebase (`docs/`)

Any files placed under `docs/` in the hub repo (including nested subdirectories like `docs/api/auth.md` or `docs/runbooks/deploy.md`) are synced once into `~/.ai-warehouse/docs/` (default user scope) or `.ai-docs/` (when initialized with `--project`; customizable via `docsDir` in `warehouse.yaml`).

To make every AI tool aware of the knowledgebase without bloating prompt context, `aiw` automatically maintains a compact **Team Knowledgebase** index (file paths + 1-line summaries from YAML frontmatter `description`/`title` or first `# Heading`) inside each tool's managed rules (`AGENTS.md`, `CLAUDE.md`, `.github/copilot-instructions.md`, or `aiw-knowledgebase.mdc`/`.md`).

Knowledgebase docs support the full lifecycle:
- `aiw push doc:api/auth.md` or `aiw push --type docs` to share local additions/edits via PR
- `aiw ignore add doc:onboarding.md` to skip and prune specific docs locally
- `aiw uninstall doc:api/auth.md --ignore` to remove and ignore a doc (automatically updating the index)

## Commands

| Command | What it does |
|---|---|
| `aiw init <repo-url>` | Attach a hub repo, clone, install, inject hooks (user-wide by default). `--project`/`-p` (or `--scope user\|project`), `--tools <ids>`, `--force`, `--no-prompt`, `--yes` |
| `aiw pull` | Hub → AI tools & synced `docs/` (prunes deleted/ignored assets; interactively prompts `[i]nstall / [s]kip / [g] ignore` for missing CLIs in a TTY). `--dry-run`, `--quiet`/`-q`, `--no-prompt`, `--install-clis`, `--yes`/`-y` |
| `aiw push [items...]` | Share local skills, rules, docs, or MCP servers → branch `aiw/<user>` → PR. Supports `skill:<n>`, `rule:<n>`, `doc:<path>`, `mcp:<n>`, `--type`, `--from`, `-i`/`--interactive`, `--dry-run` |
| `aiw cli list` | Show registered team CLIs, presence/ignored status, OS install command, and URL |
| `aiw cli install [name...]` | Install missing (or specific) CLIs (`[i]nstall / [s]kip / [g] ignore`, `--yes`, `--dry-run`) |
| `aiw cli add <name>` | Register a CLI (`--check`, `--install*`, `--uninstall*`, `--url`) and share via PR |
| `aiw ignore add\|remove\|list` | Ignore specific `skill:<n>`, `rule:<n>`, `doc:<path>`, `mcp:<n>`, or `cli:<n>` on this machine (immediately prunes ignored local managed entries) |
| `aiw list [type]` | Inventory across active tools; `type` = `skills`, `rules`, `mcp`, `hooks`, `clis`, `docs` |
| `aiw status` | Hub, scope, ignored list, last pull, doctor summary, and concrete to-share items |
| `aiw doctor` | Diagnostics with fix hints (checks synced docs and skips ignored CLIs); exit 1 on failure |
| `aiw uninstall [items...]` | Remove all managed resources, or concrete `skill:<n>`, `rule:<n>`, `doc:<path>`, `mcp:<n>`, `cli:<n>` items (`--ignore`, `--yes`, `--dry-run`) |

Global flags available on every command: `--json` (structured JSON output; implies `--non-interactive`) and `--non-interactive` (never prompt on `stdin`).

Push flow: selected changes are committed to `aiw/<username>` and force-pushed, updating your open PR instead of opening duplicates. On non-API hosts (GitLab, etc.) the branch is pushed cleanly and you open the PR by hand. **Secrets never go into the hub** — `env` and `headers` are automatically stripped when sharing local MCP servers.

## How state is tracked

Everything `aiw` writes is recorded as JSON in `~/.ai-warehouse/projects/<slug>/state.json` (`managed` entries: files, markdown blocks, MCP keys, hook entries). Both `pull` (when hub items are deleted) and `uninstall` revert only those managed entries while preserving user-created content.

## Roadmap / TODO

- [ ] **Secret-safe MCP environment templates:** Support `requiredEnv` placeholders in `mcp/mcp.yaml` resolved from a local untracked `~/.ai-warehouse/secrets.env`, with `aiw doctor` reporting missing tokens.
- [ ] **`aiw diff` & local-edit conflict protection on `pull`:** Preview incoming hub changes vs. local tool files and warn/protect before overwriting unpushed local edits during `aiw pull`.
- [ ] **`aiw validate` hub linter & secret scanner:** Validate `warehouse.yaml`, `mcp.yaml`, `clis.yaml`, `tools/*.yaml`, and `SKILL.md` frontmatter, and block accidental credential leaks in CI and pre-push checks.

## Development

```bash
go vet ./...
go test -v ./...     # fully isolated unit & CLI tests, no network needed
go build -o aiw ./cmd/aiwarehouse
```
