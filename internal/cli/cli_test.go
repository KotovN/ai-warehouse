package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/KotovN/ai-warehouse/internal/config"
	"github.com/KotovN/ai-warehouse/internal/tool"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
)

func setupIsolatedEnv(t *testing.T) (home, hubDir, projDir string) {
	t.Helper()
	// Clear CI and AI agent environment variables so tests behave deterministically
	// even when executed inside GitHub Actions or an AI coding agent session.
	for _, k := range truthyEnvVars {
		t.Setenv(k, "")
	}
	for _, k := range fallbackAgentEnvVars {
		t.Setenv(k, "")
	}
	for _, k := range tool.AgentEnvVars() {
		t.Setenv(k, "")
	}
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Cleanup(func() { _ = config.RemoveAll(home) })

	hubDir = t.TempDir()
	t.Cleanup(func() { _ = config.RemoveAll(hubDir) })
	r, err := git.PlainInit(hubDir, false)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(hubDir, "warehouse.yaml"), []byte("team: demo\n"), 0o644)
	os.MkdirAll(filepath.Join(hubDir, "skills", "hello"), 0o755)
	os.WriteFile(filepath.Join(hubDir, "skills", "hello", "SKILL.md"), []byte("# Hello\n"), 0o644)
	os.MkdirAll(filepath.Join(hubDir, "rules"), 0o755)
	os.WriteFile(filepath.Join(hubDir, "rules", "style.md"), []byte("Be concise.\n"), 0o644)
	os.MkdirAll(filepath.Join(hubDir, "mcp"), 0o755)
	os.WriteFile(filepath.Join(hubDir, "mcp", "mcp.yaml"), []byte("servers:\n  fs:\n    command: npx\n"), 0o644)
	os.MkdirAll(filepath.Join(hubDir, "clis"), 0o755)
	os.WriteFile(filepath.Join(hubDir, "clis", "clis.yaml"), []byte("clis:\n  go:\n    check: go version\n    url: https://go.dev\n    install: winget install GoLang.Go\n  fakecli:\n    check: definitely-missing-cmd-xyz --version\n    url: https://example.test/fakecli\n    install:\n      windows: echo install-win\n      darwin: echo install-mac\n      linux: echo install-linux\n    uninstall:\n      windows: echo uninstall-win\n      darwin: echo uninstall-mac\n      linux: echo uninstall-linux\n"), 0o644)
	os.MkdirAll(filepath.Join(hubDir, "docs"), 0o755)
	os.WriteFile(filepath.Join(hubDir, "docs", "onboarding.md"), []byte("# Welcome\n"), 0o644)
	os.MkdirAll(filepath.Join(hubDir, "tools"), 0o755)
	os.WriteFile(filepath.Join(hubDir, "tools", "windsurf.yaml"), []byte("id: windsurf\nagentEnv:\n  - WINDSURF_AGENT\ndetect:\n  - .windsurf\nproject:\n  skills: .windsurf/skills\n"), 0o644)

	w, err := r.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Add("."); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Commit("seed hub", &git.CommitOptions{
		Author: &object.Signature{Name: "test", Email: "test@local", When: time.Now()},
	}); err != nil {
		t.Fatal(err)
	}

	projDir = t.TempDir()
	return home, hubDir, projDir
}

func execCLI(t *testing.T, cwd, stdin string, args ...string) (string, string, error) {
	t.Helper()
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(cwd); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	var outBuf, errBuf bytes.Buffer
	cmd := New()
	cmd.SetOut(&outBuf)
	cmd.SetErr(&errBuf)
	cmd.SetIn(strings.NewReader(stdin))
	cmd.SetArgs(args)
	err = cmd.Execute()
	return outBuf.String(), errBuf.String(), err
}

func TestEndToEndProjectFlow(t *testing.T) {
	_, hubDir, projDir := setupIsolatedEnv(t)

	// 1. init with --project and explicit tools (including antigravity!)
	out, _, err := execCLI(t, projDir, "", "init", hubDir, "--project", "--tools", "cursor,antigravity")
	if err != nil {
		t.Fatalf("init failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "antigravity") || !strings.Contains(out, "cursor") {
		t.Fatalf("expected antigravity and cursor installed:\n%s", out)
	}

	// 2. pull --quiet (used by session-start hooks!) succeeds silently
	out, _, err = execCLI(t, projDir, "", "pull", "--quiet")
	if err != nil {
		t.Fatalf("pull --quiet failed: %v", err)
	}
	if strings.TrimSpace(out) != "" {
		t.Fatalf("pull --quiet should produce no stdout, got:\n%s", out)
	}

	// 3. Running from a nested subdirectory resolves the project partition
	subDir := filepath.Join(projDir, "src", "pkg")
	os.MkdirAll(subDir, 0o755)
	out, _, err = execCLI(t, subDir, "", "status")
	if err != nil {
		t.Fatalf("status from subdir failed: %v", err)
	}
	if !strings.Contains(out, "scope:     project") {
		t.Fatalf("unexpected status:\n%s", out)
	}

	// 4. list rules & docs work
	out, _, err = execCLI(t, projDir, "", "list", "rules")
	if err != nil || !strings.Contains(out, "style") {
		t.Fatalf("list rules: err=%v out=%s", err, out)
	}
	out, _, err = execCLI(t, projDir, "", "list", "docs")
	if err != nil || !strings.Contains(out, "onboarding.md") {
		t.Fatalf("list docs: err=%v out=%s", err, out)
	}

	// 5. cli list & cli install --dry-run
	out, _, err = execCLI(t, projDir, "", "cli", "list")
	if err != nil || !strings.Contains(out, "fakecli") || !strings.Contains(out, "https://example.test/fakecli") {
		t.Fatalf("cli list: err=%v out=%s", err, out)
	}
	out, _, err = execCLI(t, projDir, "", "cli", "install", "--dry-run")
	if err != nil || !strings.Contains(out, "[dry-run] fakecli:") {
		t.Fatalf("cli install --dry-run: err=%v out=%s", err, out)
	}

	// 6. Selective push on GenericGit (local repo) exits 0 and pushes only selected skill
	os.MkdirAll(filepath.Join(projDir, ".cursor", "skills", "eli5"), 0o755)
	os.WriteFile(filepath.Join(projDir, ".cursor", "skills", "eli5", "SKILL.md"), []byte("simple english\n"), 0o644)
	os.MkdirAll(filepath.Join(projDir, ".cursor", "skills", "other"), 0o755)
	os.WriteFile(filepath.Join(projDir, ".cursor", "skills", "other", "SKILL.md"), []byte("other\n"), 0o644)

	out, _, err = execCLI(t, projDir, "", "push", "skill:eli5")
	if err != nil {
		t.Fatalf("selective push failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "added: eli5") || strings.Contains(out, "other") || !strings.Contains(out, "pushed branch") {
		t.Fatalf("unexpected push output:\n%s", out)
	}

	// 7. Uninstall --dry-run shows real entry count (>2) and uninstall cleans up
	out, _, err = execCLI(t, projDir, "", "uninstall", "--dry-run")
	if err != nil {
		t.Fatalf("uninstall --dry-run: %v", err)
	}
	if strings.Contains(out, "(2 managed entries)") {
		t.Fatalf("dry-run printed adapter count instead of entry count:\n%s", out)
	}
	out, _, err = execCLI(t, projDir, "", "uninstall")
	if err != nil {
		t.Fatalf("uninstall failed: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(projDir, ".cursor", "skills", "hello")); !os.IsNotExist(err) {
		t.Fatal("managed skill hello should be removed on uninstall")
	}
	// User-created eli5 skill must survive uninstall!
	if _, err := os.Stat(filepath.Join(projDir, ".cursor", "skills", "eli5", "SKILL.md")); err != nil {
		t.Fatalf("user-created skill should survive uninstall: %v", err)
	}
}

func TestUserScopeIsDefaultAndWorksFromOtherDirectory(t *testing.T) {
	home, hubDir, projDir := setupIsolatedEnv(t)

	// Conflicting flags are rejected.
	if _, _, err := execCLI(t, projDir, "", "init", hubDir, "--project", "--scope", "user"); err == nil {
		t.Fatal("expected error combining --project with --scope user")
	}

	// Default `aiw init` (no --scope or --project flag) installs user-wide.
	out, _, err := execCLI(t, projDir, "", "init", hubDir, "--tools", "antigravity,vscode", "--no-prompt")
	if err != nil {
		t.Fatalf("default user-scope init failed: %v\n%s", err, out)
	}
	// Installed under ~/.gemini/config/skills/hello/SKILL.md and ~/.ai-warehouse/docs/onboarding.md
	if _, err := os.Stat(filepath.Join(home, ".gemini", "config", "skills", "hello", "SKILL.md")); err != nil {
		t.Fatalf("antigravity user-scope skill missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".ai-warehouse", "docs", "onboarding.md")); err != nil {
		t.Fatalf("user-scope knowledgebase doc missing: %v", err)
	}
	// VS Code user preset must not pollute ~/.github/copilot-instructions.md.
	if _, err := os.Stat(filepath.Join(home, ".github")); !os.IsNotExist(err) {
		t.Fatal("vscode user scope should not create ~/.github")
	}

	// Running status and pull from an unrelated project directory must find the user partition!
	otherDir := t.TempDir()
	out, _, err = execCLI(t, otherDir, "", "status")
	if err != nil {
		t.Fatalf("status from unrelated dir failed for user scope: %v\n%s", err, out)
	}
	if !strings.Contains(out, "scope:     user") {
		t.Fatalf("expected user scope in status:\n%s", out)
	}
	if _, _, err := execCLI(t, otherDir, "", "pull", "--quiet"); err != nil {
		t.Fatalf("pull --quiet from unrelated dir failed for user scope: %v", err)
	}
}

func TestInitRejectsUnknownTool(t *testing.T) {
	_, hubDir, projDir := setupIsolatedEnv(t)
	_, _, err := execCLI(t, projDir, "", "init", hubDir, "--tools", "cursr")
	if err == nil || !strings.Contains(err.Error(), "unknown tool") {
		t.Fatalf("expected unknown tool error, got: %v", err)
	}
}

func TestCliInstallInteractivePushAndCliAdd(t *testing.T) {
	_, hubDir, projDir := setupIsolatedEnv(t)

	if _, _, err := execCLI(t, projDir, "", "init", hubDir, "-p", "--tools", "cursor"); err != nil {
		t.Fatal(err)
	}

	// Execute actual CLI install command with --yes (runs `echo install-...`)
	out, _, err := execCLI(t, projDir, "", "cli", "install", "fakecli", "--yes")
	if err != nil {
		t.Fatalf("cli install --yes failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Installing fakecli:") || !strings.Contains(out, "install-") {
		t.Fatalf("unexpected cli install output:\n%s", out)
	}

	// Interactive push (-i): add 2 skills, pick only #1 via stdin
	os.MkdirAll(filepath.Join(projDir, ".cursor", "skills", "alpha"), 0o755)
	os.WriteFile(filepath.Join(projDir, ".cursor", "skills", "alpha", "SKILL.md"), []byte("a\n"), 0o644)
	os.MkdirAll(filepath.Join(projDir, ".cursor", "skills", "beta"), 0o755)
	os.WriteFile(filepath.Join(projDir, ".cursor", "skills", "beta", "SKILL.md"), []byte("b\n"), 0o644)

	out, _, err = execCLI(t, projDir, "1\n", "push", "-i", "--dry-run")
	if err != nil {
		t.Fatalf("interactive push failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "added: alpha") || strings.Contains(out, "added: alpha, beta") {
		t.Fatalf("expected only alpha selected:\n%s", out)
	}

	// Register a new CLI via `aiw cli add` (with uninstall command)
	out, _, err = execCLI(t, projDir, "", "cli", "add", "hex",
		"--check", "hex --version",
		"--install-windows", "mix local.hex --force",
		"--install-darwin", "mix local.hex --force",
		"--uninstall", "mix archive.uninstall hex --force",
		"--url", "https://hex.pm",
	)
	if err != nil {
		t.Fatalf("cli add failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "added: cli:hex") || !strings.Contains(out, "pushed branch") {
		t.Fatalf("unexpected cli add output:\n%s", out)
	}
}

func TestSelectiveUninstallAndIgnoreFlow(t *testing.T) {
	_, hubDir, projDir := setupIsolatedEnv(t)

	if _, _, err := execCLI(t, projDir, "", "init", hubDir, "--project", "--tools", "cursor,codex,antigravity"); err != nil {
		t.Fatal(err)
	}

	// 1. Uninstall only skill:hello (without --ignore) -> removed from all tools, rule & mcp remain.
	out, _, err := execCLI(t, projDir, "", "uninstall", "skill:hello")
	if err != nil {
		t.Fatalf("selective uninstall skill:hello failed: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(projDir, ".cursor", "skills", "hello")); !os.IsNotExist(err) {
		t.Fatal("cursor skill hello should be removed")
	}
	if _, err := os.Stat(filepath.Join(projDir, ".agents", "skills", "hello")); !os.IsNotExist(err) {
		t.Fatal("antigravity skill hello should be removed")
	}
	if _, err := os.Stat(filepath.Join(projDir, ".cursor", "mcp.json")); err != nil {
		t.Fatalf("mcp.json should remain intact: %v", err)
	}

	// 2. Uninstall mcp:fs --ignore -> removes fs and prevents pull from restoring it.
	out, _, err = execCLI(t, projDir, "", "uninstall", "mcp:fs", "--ignore")
	if err != nil {
		t.Fatalf("uninstall mcp:fs --ignore failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "added to ignore: mcp:fs") {
		t.Fatalf("expected ignore confirmation:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(projDir, ".cursor", "mcp.json")); !os.IsNotExist(err) {
		t.Fatal("empty cursor mcp.json should be removed")
	}

	// Pull restores skill:hello (not ignored), but does NOT restore mcp:fs (ignored).
	if _, _, err := execCLI(t, projDir, "", "pull", "--no-prompt"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(projDir, ".cursor", "skills", "hello", "SKILL.md")); err != nil {
		t.Fatalf("non-ignored skill:hello should be restored by pull: %v", err)
	}
	if _, err := os.Stat(filepath.Join(projDir, ".cursor", "mcp.json")); !os.IsNotExist(err) {
		t.Fatal("ignored mcp:fs must not be restored by pull")
	}

	// 3. `aiw ignore add rule:style` prunes dir rule and removes `style` from AGENTS.md
	// (keeping Team Knowledgebase index for onboarding.md until that doc is also ignored).
	out, _, err = execCLI(t, projDir, "", "ignore", "add", "rule:style")
	if err != nil {
		t.Fatalf("ignore add rule:style failed: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(projDir, ".cursor", "rules", "style.mdc")); !os.IsNotExist(err) {
		t.Fatal("ignored cursor rule should be pruned immediately")
	}
	agentsData, err := os.ReadFile(filepath.Join(projDir, "AGENTS.md"))
	if err != nil {
		t.Fatalf("AGENTS.md should remain while Team Knowledgebase doc is active: %v", err)
	}
	if strings.Contains(string(agentsData), "## style") || !strings.Contains(string(agentsData), "onboarding.md") {
		t.Fatalf("AGENTS.md should drop style and keep onboarding.md:\n%s", agentsData)
	}
	if _, _, err := execCLI(t, projDir, "", "ignore", "add", "doc:onboarding.md"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(projDir, "AGENTS.md")); !os.IsNotExist(err) {
		t.Fatal("block-only AGENTS.md should be stripped once both rules and docs are ignored")
	}

	// 4. Ignored personal local skill is hidden from status & push.
	os.MkdirAll(filepath.Join(projDir, ".cursor", "skills", "personal"), 0o755)
	os.WriteFile(filepath.Join(projDir, ".cursor", "skills", "personal", "SKILL.md"), []byte("private\n"), 0o644)
	if _, _, err := execCLI(t, projDir, "", "ignore", "add", "skill:personal"); err != nil {
		t.Fatal(err)
	}
	out, _, err = execCLI(t, projDir, "", "status")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "to share:  0 added, 0 edited") {
		t.Fatalf("ignored personal skill should not show in status:\n%s", out)
	}

	// 5. Uninstall cli:fakecli --yes --ignore runs uninstall command AND makes doctor pass!
	out, _, err = execCLI(t, projDir, "", "uninstall", "cli:fakecli", "--yes", "--ignore")
	if err != nil {
		t.Fatalf("uninstall cli:fakecli failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Uninstalling fakecli:") || !strings.Contains(out, "uninstall-") {
		t.Fatalf("expected CLI uninstall output:\n%s", out)
	}
	out, _, err = execCLI(t, projDir, "", "doctor")
	if err != nil {
		t.Fatalf("doctor should pass after ignoring fakecli: err=%v\n%s", err, out)
	}
	if !strings.Contains(out, "1 ignored") {
		t.Fatalf("doctor should mention ignored CLI:\n%s", out)
	}

	// 6. `aiw ignore list` and `aiw ignore remove`
	out, _, err = execCLI(t, projDir, "", "ignore", "list")
	if err != nil || !strings.Contains(out, "mcp:fs") || !strings.Contains(out, "cli:fakecli") {
		t.Fatalf("ignore list: err=%v out=%s", err, out)
	}
	out, _, err = execCLI(t, projDir, "", "ignore", "remove", "mcp:fs")
	if err != nil || !strings.Contains(out, "un-ignored: mcp:fs") {
		t.Fatalf("ignore remove: err=%v out=%s", err, out)
	}
	if _, _, err := execCLI(t, projDir, "", "pull", "--no-prompt"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(projDir, ".cursor", "mcp.json")); err != nil {
		t.Fatalf("un-ignored mcp:fs should be restored on pull: %v", err)
	}
}

func TestPullInteractiveCliPromptChoices(t *testing.T) {
	_, hubDir, projDir := setupIsolatedEnv(t)
	if _, _, err := execCLI(t, projDir, "", "init", hubDir, "--project", "--tools", "cursor", "--no-prompt"); err != nil {
		t.Fatal(err)
	}

	// 1. Choose [s]kip
	out, _, err := execCLI(t, projDir, "s\n", "pull", "--install-clis")
	if err != nil {
		t.Fatalf("pull prompt skip failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Action: [i]nstall, [s]kip, [g] ignore") || !strings.Contains(out, "skipped fakecli") {
		t.Fatalf("unexpected skip output:\n%s", out)
	}

	// 2. Choose [i]nstall
	out, _, err = execCLI(t, projDir, "i\n", "pull", "--install-clis")
	if err != nil {
		t.Fatalf("pull prompt install failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Installing fakecli:") || !strings.Contains(out, "install-") {
		t.Fatalf("unexpected install output:\n%s", out)
	}

	// 3. Choose [g] ignore -> persisted, so subsequent pull does not prompt and doctor passes
	out, _, err = execCLI(t, projDir, "g\n", "pull", "--install-clis")
	if err != nil {
		t.Fatalf("pull prompt ignore failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "ignored cli:fakecli") {
		t.Fatalf("unexpected ignore output:\n%s", out)
	}
	out, _, err = execCLI(t, projDir, "", "pull", "--install-clis")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "Missing CLI: fakecli") {
		t.Fatalf("ignored CLI must not prompt again:\n%s", out)
	}
	out, _, err = execCLI(t, projDir, "", "cli", "list")
	if err != nil || !strings.Contains(out, "ignored") {
		t.Fatalf("cli list should show ignored status:\n%s", out)
	}
}

func TestKnowledgebaseDocsEndToEnd(t *testing.T) {
	_, hubDir, projDir := setupIsolatedEnv(t)

	// Add nested doc in hub and commit
	os.MkdirAll(filepath.Join(hubDir, "docs", "api"), 0o755)
	os.WriteFile(filepath.Join(hubDir, "docs", "api", "auth.md"), []byte("---\ndescription: Auth & JWT flow\n---\n# Auth\n"), 0o644)
	r, err := git.PlainOpen(hubDir)
	if err != nil {
		t.Fatal(err)
	}
	w, err := r.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Add("."); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Commit("add nested doc", &git.CommitOptions{
		Author: &object.Signature{Name: "test", Email: "test@local", When: time.Now()},
	}); err != nil {
		t.Fatal(err)
	}

	// 1. Init (--project) syncs docs into .ai-docs/ and creates KB indexes in Cursor, Codex, Antigravity
	out, _, err := execCLI(t, projDir, "", "init", hubDir, "--project", "--tools", "cursor,codex,antigravity", "--no-prompt")
	if err != nil {
		t.Fatalf("init failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "docs: 2 synced (.ai-docs)") {
		t.Fatalf("expected docs synced line:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(projDir, ".ai-docs", "api", "auth.md")); err != nil {
		t.Fatalf("nested doc not synced: %v", err)
	}
	agents, err := os.ReadFile(filepath.Join(projDir, "AGENTS.md"))
	if err != nil || !strings.Contains(string(agents), "Auth & JWT flow") {
		t.Fatalf("AGENTS.md missing KB index: err=%v\n%s", err, agents)
	}

	// 2. Ignore fakecli so doctor passes, verify doctor includes docs check
	if _, _, err := execCLI(t, projDir, "", "ignore", "add", "cli:fakecli"); err != nil {
		t.Fatal(err)
	}
	out, _, err = execCLI(t, projDir, "", "doctor")
	if err != nil || !strings.Contains(out, "2 doc(s) synced at .ai-docs") {
		t.Fatalf("doctor docs check: err=%v\n%s", err, out)
	}

	// 3. Add a local knowledgebase doc and push just that doc
	os.MkdirAll(filepath.Join(projDir, ".ai-docs", "runbooks"), 0o755)
	os.WriteFile(filepath.Join(projDir, ".ai-docs", "runbooks", "deploy.md"), []byte("# Deploy\n"), 0o644)
	out, _, err = execCLI(t, projDir, "", "status")
	if err != nil || !strings.Contains(out, "doc:runbooks/deploy.md") {
		t.Fatalf("status should list added doc:\n%s", out)
	}
	out, _, err = execCLI(t, projDir, "", "push", "doc:runbooks/deploy.md")
	if err != nil || !strings.Contains(out, "added: doc:runbooks/deploy.md") {
		t.Fatalf("push doc failed: err=%v\n%s", err, out)
	}

	// 4. Selective uninstall + ignore of doc:api/auth.md updates both disk and indexes offline
	out, _, err = execCLI(t, projDir, "", "uninstall", "doc:api/auth.md", "--ignore")
	if err != nil {
		t.Fatalf("uninstall doc --ignore failed: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(projDir, ".ai-docs", "api", "auth.md")); !os.IsNotExist(err) {
		t.Fatal("uninstalled doc should be deleted")
	}
	agentsAfter, _ := os.ReadFile(filepath.Join(projDir, "AGENTS.md"))
	if strings.Contains(string(agentsAfter), "api/auth.md") || !strings.Contains(string(agentsAfter), "onboarding.md") {
		t.Fatalf("AGENTS.md KB index not refreshed:\n%s", agentsAfter)
	}
	curIdx, _ := os.ReadFile(filepath.Join(projDir, ".cursor", "rules", "aiw-knowledgebase.mdc"))
	if strings.Contains(string(curIdx), "api/auth.md") || !strings.Contains(string(curIdx), "onboarding.md") {
		t.Fatalf("cursor KB index not refreshed:\n%s", curIdx)
	}

	// Subsequent pull must NOT restore ignored doc:api/auth.md
	if _, _, err := execCLI(t, projDir, "", "pull", "--no-prompt"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(projDir, ".ai-docs", "api", "auth.md")); !os.IsNotExist(err) {
		t.Fatal("ignored doc must not be restored on pull")
	}

	// Un-ignore and pull restores it
	if _, _, err := execCLI(t, projDir, "", "ignore", "remove", "doc:api/auth.md"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := execCLI(t, projDir, "", "pull", "--no-prompt"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(projDir, ".ai-docs", "api", "auth.md")); err != nil {
		t.Fatalf("un-ignored doc should be restored: %v", err)
	}

	// 5. Full uninstall removes managed docs while preserving user-created runbooks/deploy.md
	if _, _, err := execCLI(t, projDir, "", "uninstall"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(projDir, ".ai-docs", "onboarding.md")); !os.IsNotExist(err) {
		t.Fatal("managed doc should be removed on full uninstall")
	}
	if _, err := os.Stat(filepath.Join(projDir, ".ai-docs", "runbooks", "deploy.md")); err != nil {
		t.Fatalf("user-created local doc must survive uninstall: %v", err)
	}
}

func TestAgentNativeSkillJSONAndNonInteractive(t *testing.T) {
	_, hubDir, projDir := setupIsolatedEnv(t)

	// 1. init --json outputs valid JSON, never prompts, and auto-installs built-in ai-warehouse skill.
	out, _, err := execCLI(t, projDir, "", "init", hubDir, "--project", "--tools", "cursor,antigravity", "--json")
	if err != nil {
		t.Fatalf("init --json failed: %v\n%s", err, out)
	}
	var initResp syncJSONOutput
	if err := json.Unmarshal([]byte(out), &initResp); err != nil {
		t.Fatalf("init --json produced invalid JSON: %v\n%s", err, out)
	}
	if initResp.Action != "init" || initResp.Scope != "project" || len(initResp.Installed) != 2 || len(initResp.MissingClis) != 1 {
		t.Fatalf("unexpected init JSON payload: %+v", initResp)
	}
	for _, dir := range []string{
		filepath.Join(projDir, ".cursor", "skills", tool.BuiltinSkillName),
		filepath.Join(projDir, ".agents", "skills", tool.BuiltinSkillName),
	} {
		if !tool.IsUnmodifiedBuiltinSkill(dir) {
			t.Fatalf("expected built-in skill at %s", dir)
		}
	}

	// 2. status --json must report 0 added/edited (built-in skill must not pollute diff).
	out, _, err = execCLI(t, projDir, "", "status", "--json")
	if err != nil {
		t.Fatalf("status --json failed: %v\n%s", err, out)
	}
	var statusResp map[string]any
	if err := json.Unmarshal([]byte(out), &statusResp); err != nil {
		t.Fatalf("status --json invalid: %v\n%s", err, out)
	}
	addedArr, _ := statusResp["added"].([]any)
	editedArr, _ := statusResp["edited"].([]any)
	if len(addedArr) != 0 || len(editedArr) != 0 {
		t.Fatalf("built-in skill should not appear in status diff: %s", out)
	}

	// 3. list --json includes ai-warehouse in tool skills inventory.
	out, _, err = execCLI(t, projDir, "", "list", "--json")
	if err != nil {
		t.Fatalf("list --json failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, `"ai-warehouse"`) {
		t.Fatalf("list --json should include ai-warehouse skill:\n%s", out)
	}

	// 4. Simulated AI coding agent environment (CLAUDECODE=1) prevents stdin hangs:
	//    - `pull --install-clis` skips interactive prompts without blocking
	//    - `push -i` fails fast with an actionable message
	//    - `cli install` without --yes fails fast with an actionable message
	t.Setenv("CLAUDECODE", "1")

	out, _, err = execCLI(t, projDir, "i\n", "pull", "--install-clis")
	if err != nil {
		t.Fatalf("agent pull --install-clis should not fail or hang: %v\n%s", err, out)
	}
	if strings.Contains(out, "Action: [i]nstall") {
		t.Fatalf("agent env must suppress interactive CLI prompt:\n%s", out)
	}

	if _, _, err := execCLI(t, projDir, "1\n", "push", "-i", "--dry-run"); err == nil || !strings.Contains(err.Error(), "non-interactive") {
		t.Fatalf("expected push -i to reject non-interactive agent mode, got: %v", err)
	}

	if _, _, err := execCLI(t, projDir, "i\n", "cli", "install", "fakecli"); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("expected cli install without --yes to fail fast in non-interactive mode, got: %v", err)
	}

	// Custom IDE added in <hub>/tools/windsurf.yaml declares agentEnv: [WINDSURF_AGENT] -> must also trigger non-interactive mode!
	t.Setenv("CLAUDECODE", "")
	t.Setenv("WINDSURF_AGENT", "1")
	if _, _, err := execCLI(t, projDir, "1\n", "push", "-i", "--dry-run"); err == nil || !strings.Contains(err.Error(), "non-interactive") {
		t.Fatalf("expected custom tool agentEnv WINDSURF_AGENT to enforce non-interactive mode, got: %v", err)
	}

	// 5. `--json` works cleanly for cli install --yes, ignore add/list, push --dry-run, doctor, and uninstall.
	out, _, err = execCLI(t, projDir, "", "cli", "install", "fakecli", "--yes", "--json")
	if err != nil {
		t.Fatalf("cli install --yes --json failed: %v\n%s", err, out)
	}
	var cliInstallResp map[string]any
	if err := json.Unmarshal([]byte(out), &cliInstallResp); err != nil {
		t.Fatalf("cli install --yes --json invalid JSON (subprocess stdout leaked?): %v\n%s", err, out)
	}

	out, _, err = execCLI(t, projDir, "", "ignore", "add", "cli:fakecli", "--json")
	if err != nil {
		t.Fatalf("ignore add --json failed: %v\n%s", err, out)
	}
	if err := json.Unmarshal([]byte(out), &map[string]any{}); err != nil {
		t.Fatalf("ignore add --json invalid: %v\n%s", err, out)
	}

	out, _, err = execCLI(t, projDir, "", "doctor", "--json")
	if err != nil {
		t.Fatalf("doctor --json failed: %v\n%s", err, out)
	}
	var docResp map[string]any
	if err := json.Unmarshal([]byte(out), &docResp); err != nil || docResp["ok"] != true {
		t.Fatalf("doctor --json unexpected: err=%v out=%s", err, out)
	}

	os.MkdirAll(filepath.Join(projDir, ".cursor", "skills", "agent-created"), 0o755)
	os.WriteFile(filepath.Join(projDir, ".cursor", "skills", "agent-created", "SKILL.md"), []byte("# Agent skill\n"), 0o644)
	out, _, err = execCLI(t, projDir, "", "push", "--dry-run", "--json")
	if err != nil {
		t.Fatalf("push --dry-run --json failed: %v\n%s", err, out)
	}
	var pushResp pushJSONOutput
	if err := json.Unmarshal([]byte(out), &pushResp); err != nil || len(pushResp.Added) != 1 || pushResp.Added[0] != "agent-created" {
		t.Fatalf("push --dry-run --json unexpected: err=%v resp=%+v\n%s", err, pushResp, out)
	}

	out, _, err = execCLI(t, projDir, "", "uninstall", "skill:hello", "--json")
	if err != nil {
		t.Fatalf("uninstall --json failed: %v\n%s", err, out)
	}
	if err := json.Unmarshal([]byte(out), &map[string]any{}); err != nil {
		t.Fatalf("uninstall --json invalid: %v\n%s", err, out)
	}
}
