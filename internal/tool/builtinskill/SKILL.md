---
name: ai-warehouse
description: >-
  Manage and sync the team's shared AI setup (skills, rules, knowledgebase docs,
  MCP servers, CLI tools, and custom IDE definitions) with the `aiw` CLI.
  Activate whenever the user asks to pull/sync team AI configs, share or push a
  local skill/rule/doc/MCP server via PR, inspect warehouse status, install or
  register team CLIs, ignore or uninstall synced assets, or support a new IDE.
---

# ai-warehouse (`aiw`) Agent Guide

`aiw` (alias `aiwarehouse`) synchronizes a team's shared AI assets from a Git hub repository into local AI coding tools (Cursor, Claude Code, Codex, VS Code, OpenCode, Antigravity, and custom `tools/<id>.yaml` IDEs) and shares local improvements back via pull requests.

## Golden Rules When Running `aiw` as an Agent

1. **Always pass `--json`** when inspecting or executing `aiw` commands. `--json` produces structured JSON on stdout and automatically forces `--non-interactive` so `aiw` will **never hang waiting for stdin**.
2. **Never pass `-i` (`--interactive`)** as an agent. Pass explicit selectors (`skill:<name>`, `rule:<name>`, `doc:<relpath>`, `mcp:<name>`, `cli:<name>`) instead.
3. **Confirm destructive or system-modifying actions with the user first** (such as `aiw cli install --yes`, `aiw uninstall`, or `aiw push`), previewing with `--dry-run --json` beforehand.
4. **Never commit secrets into the hub.** `aiw push` automatically strips `env` and `headers` from MCP servers, and you must never hardcode tokens or API keys inside skills, rules, or docs.

## Resource Selector Syntax

Use canonical `kind:name` selectors across `push`, `ignore`, and `uninstall`:
- `skill:<name>` — skill folder (e.g. `skill:eli5`)
- `rule:<name>` — rule file without extension (e.g. `rule:code-style`)
- `doc:<relpath>` — relative path under synced docs (e.g. `doc:api/auth.md`)
- `mcp:<name>` — MCP server key (e.g. `mcp:fs`)
- `cli:<name>` — team CLI key from `clis/clis.yaml` (e.g. `cli:gh`)

## Common Agent Workflows

### 1. Check sync state, health, and pending local changes
```bash
aiw status --json
aiw list --json          # or filter: skills | rules | docs | mcp | clis | hooks
aiw doctor --json
```
- `status --json` shows the attached hub repo, active scope (`user` by default, or `project` if initialized with `--project`), ignored items, doctor summary, and `toShare.items` ready to push.

### 2. Pull latest team skills, rules, docs, and MCP configs
```bash
aiw pull --dry-run --json
aiw pull --json
```
- Refreshes the hub clone, installs updated assets, prunes assets deleted from the hub, and reports any missing team CLIs under `missingClis`.
- To attach a warehouse for the first time:
  - User-wide (default, applies across the whole machine): `aiw init <repo-url> --json`
  - Current repo only: `aiw init <repo-url> --project --json`

### 3. Share local additions or edits back to the team via PR
```bash
# 1. Preview what changed locally
aiw push --dry-run --json

# 2. Push only the specific item(s) the user wants to share
aiw push skill:my-skill doc:api/auth.md --json

# Or push by category (skills, rules, docs, mcp) or from a specific IDE
aiw push --type skills --json
aiw push --from antigravity skill:my-skill --json
```
- `aiw push` commits selected changes to branch `aiw/<username>`, force-pushes, and opens (or updates) the user's pull request. Requires `GITHUB_TOKEN` or `GH_TOKEN` for GitHub PR creation.

### 4. Manage team CLI tools
```bash
aiw cli list --json
aiw cli install --dry-run --json
aiw cli install <name> --yes --json

# Register a new team CLI in clis/clis.yaml and open a hub PR
aiw cli add <name> --check "<name> --version" --install "<cmd>" --url "<https://...>" --json
```
*(Per-OS commands are also supported via `--install-windows`, `--install-darwin`, `--install-linux`, and `--uninstall*`.)*

### 5. Ignore or selectively uninstall assets on this machine
```bash
# Ignore an asset (skips future pulls, hides from status/push/doctor, and prunes managed copy)
aiw ignore add cli:hex mcp:fs --json
aiw ignore list --json
aiw ignore remove cli:hex --json

# Remove specific managed asset(s); add --ignore so future pulls do not restore them
aiw uninstall skill:old-skill --ignore --json
```

### 6. Add support for a new IDE declaratively (zero code changes)
To support another IDE/agent for the team, add `tools/<id>.yaml` to the hub repo (or `~/.ai-warehouse/tools/<id>.yaml` locally):

```yaml
id: windsurf
agentEnv:
  - WINDSURF_AGENT       # optional env var(s) that force non-interactive agent mode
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
Any IDE spec with a `skills` path automatically receives all team skills plus this `ai-warehouse` skill on `aiw pull`.
