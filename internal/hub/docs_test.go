package hub

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KotovN/ai-warehouse/internal/config"
	"github.com/KotovN/ai-warehouse/internal/provider"
)

func TestLoadDocsNestedAndSummary(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "docs", "api"), 0o755)
	os.MkdirAll(filepath.Join(root, "docs", ".hidden"), 0o755)
	os.WriteFile(filepath.Join(root, "docs", "architecture.md"), []byte("# System Architecture\n\nDetails here.\n"), 0o644)
	os.WriteFile(filepath.Join(root, "docs", "api", "auth.md"), []byte("---\ntitle: Auth\ndescription: Authentication & JWT flow\n---\n# Auth\n"), 0o644)
	os.WriteFile(filepath.Join(root, "docs", ".DS_Store"), []byte("junk"), 0o644)
	os.WriteFile(filepath.Join(root, "docs", ".hidden", "skip.md"), []byte("skip"), 0o644)

	docs, err := LoadDocs(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(docs) != 2 {
		t.Fatalf("expected 2 docs, got %+v", docs)
	}
	if docs[0].Path != "api/auth.md" || docs[0].Summary != "Authentication & JWT flow" {
		t.Fatalf("doc[0]: %+v", docs[0])
	}
	if docs[1].Path != "architecture.md" || docs[1].Summary != "System Architecture" {
		t.Fatalf("doc[1]: %+v", docs[1])
	}
}

func TestSyncDocsPullPruneAndCustomDir(t *testing.T) {
	isolateHome(t)
	repo := fixtureRepo(t)
	os.WriteFile(filepath.Join(repo, "warehouse.yaml"), []byte("team: demo\ndocsDir: team-kb\n"), 0o644)
	os.MkdirAll(filepath.Join(repo, "docs", "api"), 0o755)
	os.WriteFile(filepath.Join(repo, "docs", "api", "auth.md"), []byte("# Auth\n"), 0o644)
	os.WriteFile(filepath.Join(repo, "docs", "overview.md"), []byte("# Overview\n"), 0o644)

	projRoot := t.TempDir()
	part := config.PartitionFor(projRoot)
	if err := part.Ensure(); err != nil {
		t.Fatal(err)
	}

	s := Syncer{Root: projRoot, RepoPath: repo, Partition: part, Tools: []string{"cursor", "codex"}}
	report, err := s.Pull(false)
	if err != nil {
		t.Fatal(err)
	}
	if report.DocsSynced != 2 || report.DocsDir != "team-kb" {
		t.Fatalf("report docs: %+v", report)
	}
	if _, err := os.Stat(filepath.Join(projRoot, "team-kb", "api", "auth.md")); err != nil {
		t.Fatalf("synced doc missing: %v", err)
	}
	// Knowledgebase index rule created for both Cursor (dir) and Codex (AGENTS.md block).
	idxBytes, err := os.ReadFile(filepath.Join(projRoot, ".cursor", "rules", "aiw-knowledgebase.mdc"))
	if err != nil || !strings.Contains(string(idxBytes), "team-kb/api/auth.md") {
		t.Fatalf("cursor kb index: err=%v content=%s", err, idxBytes)
	}
	agentsBytes, err := os.ReadFile(filepath.Join(projRoot, "AGENTS.md"))
	if err != nil || !strings.Contains(string(agentsBytes), "team-kb/overview.md") {
		t.Fatalf("AGENTS.md kb index: err=%v content=%s", err, agentsBytes)
	}

	// Delete docs/api/auth.md from hub and pull again -> pruned & empty api/ dir removed.
	os.Remove(filepath.Join(repo, "docs", "api", "auth.md"))
	report2, err := s.Pull(false)
	if err != nil {
		t.Fatal(err)
	}
	if report2.Pruned != 1 {
		t.Fatalf("expected 1 pruned doc, got %+v", report2)
	}
	if _, err := os.Stat(filepath.Join(projRoot, "team-kb", "api")); !os.IsNotExist(err) {
		t.Fatal("empty team-kb/api dir should be pruned")
	}
}

func TestPushDocsSelectiveAndIgnore(t *testing.T) {
	isolateHome(t)
	origin := initHub(t)
	os.MkdirAll(filepath.Join(origin, "docs"), 0o755)
	os.WriteFile(filepath.Join(origin, "docs", "arch.md"), []byte("# Arch v1\n"), 0o644)
	commitWorktree(t, origin, "add arch doc")

	projRoot := t.TempDir()
	os.MkdirAll(filepath.Join(projRoot, ".ai-docs", "runbooks"), 0o755)
	os.WriteFile(filepath.Join(projRoot, ".ai-docs", "arch.md"), []byte("# Arch v2\n"), 0o644)
	os.WriteFile(filepath.Join(projRoot, ".ai-docs", "runbooks", "deploy.md"), []byte("# Deploy\n"), 0o644)
	os.WriteFile(filepath.Join(projRoot, ".ai-docs", "private.md"), []byte("# Private\n"), 0o644)

	part := config.PartitionFor(projRoot)
	if err := part.Ensure(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = config.RemoveAll(part.Root) })

	p := Pusher{
		Root:      projRoot,
		Partition: part,
		Repo:      &fakeRepo{GenericGit: provider.GenericGit{Remote: origin}},
		Username:  "alice",
		Ignore:    []string{"doc:private.md"},
	}

	// Selective push of only doc:runbooks/deploy.md
	report, err := p.PushWithOptions(PushOptions{Select: []string{`doc:runbooks\deploy.md`}})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Added) != 1 || report.Added[0] != "doc:runbooks/deploy.md" || len(report.Edited) != 0 {
		t.Fatalf("selective doc push report: %+v", report)
	}
	if got := branchFile(t, origin, report.Branch, "docs/runbooks/deploy.md"); got != "# Deploy\n" {
		t.Fatalf("pushed doc content: %q", got)
	}
	if got := branchFile(t, origin, report.Branch, "docs/arch.md"); got != "# Arch v1\n" {
		t.Fatalf("unselected arch.md should remain v1, got: %q", got)
	}

	// Push --type docs shares arch.md + deploy.md, but NOT ignored private.md.
	report2, err := p.PushWithOptions(PushOptions{DryRun: true, Types: []string{"docs"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(report2.Added) != 1 || report2.Added[0] != "doc:runbooks/deploy.md" || len(report2.Edited) != 1 || report2.Edited[0] != "doc:arch.md" {
		t.Fatalf("type docs report: %+v", report2)
	}
}
