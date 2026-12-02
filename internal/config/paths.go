package config

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Partition holds the paths of one project's machine-data directory.
type Partition struct {
	Root     string // e.g. ~/.ai-warehouse/projects/my-project-3f2a
	Repo     string // clone of the hub repo
	Worktree string // disposable fresh clone used by push
	Config   string // config.yaml path
	State    string // state.json path
}

// Home returns the machine data home (~/.ai-warehouse).
func Home() string {
	h, err := os.UserHomeDir()
	if err != nil {
		return ".ai-warehouse"
	}
	return filepath.Join(h, ".ai-warehouse")
}

// UserToolsDir returns the directory for user-defined custom tool specs (~/.ai-warehouse/tools).
func UserToolsDir() string {
	return filepath.Join(Home(), "tools")
}

// ResolveDocsDir resolves the local target directory for synced knowledgebase
// files (docs/) given an install root, scope ("project"|"user"), and optional
// warehouse.yaml docsDir override. Returns the absolute path on disk and a
// clean display path for AI agent index references.
func ResolveDocsDir(root, scope, configured string) (absDir, displayDir string, err error) {
	trimmed := strings.TrimSpace(configured)
	if scope == "user" {
		if trimmed == "" {
			return filepath.Join(Home(), "docs"), "~/.ai-warehouse/docs", nil
		}
		if trimmed == "~" || strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, `~\`) {
			h, herr := os.UserHomeDir()
			if herr != nil {
				return "", "", herr
			}
			rel := strings.TrimPrefix(strings.ReplaceAll(trimmed, `\`, "/"), "~/")
			cleanRel, perr := NormalizeDocPath(rel)
			if perr != nil {
				return "", "", fmt.Errorf("invalid docsDir %q: %w", configured, perr)
			}
			return filepath.Join(h, filepath.FromSlash(cleanRel)), "~/" + cleanRel, nil
		}
		cleanRel, perr := NormalizeDocPath(trimmed)
		if perr != nil {
			return "", "", fmt.Errorf("invalid docsDir %q: %w", configured, perr)
		}
		return filepath.Join(Home(), filepath.FromSlash(cleanRel)), "~/.ai-warehouse/" + cleanRel, nil
	}

	if trimmed == "" {
		trimmed = ".ai-docs"
	}
	if filepath.IsAbs(trimmed) || strings.HasPrefix(trimmed, "~") || strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, `\`) {
		return "", "", fmt.Errorf("invalid project docsDir %q: must be a relative path inside the project", configured)
	}
	cleanRel := path.Clean(strings.ReplaceAll(trimmed, `\`, "/"))
	if cleanRel == "." || cleanRel == ".." || strings.HasPrefix(cleanRel, "../") {
		return "", "", fmt.Errorf("invalid project docsDir %q: cannot escape project root", configured)
	}
	return filepath.Join(root, filepath.FromSlash(cleanRel)), cleanRel, nil
}

// ProjectSlug derives a stable partition directory name from a project root.
func ProjectSlug(projectRoot string) string {
	clean := filepath.Clean(projectRoot)
	h := sha1.Sum([]byte(clean))
	base := filepath.Base(clean)
	if base == "" || base == "." || base == string(filepath.Separator) || base == "/" || strings.ContainsAny(base, `/\:`) {
		base = "root"
	}
	return fmt.Sprintf("%s-%s", base, hex.EncodeToString(h[:4]))
}

// PartitionFor computes (but does not create) the partition paths for a project root.
func PartitionFor(projectRoot string) Partition {
	root := filepath.Join(Home(), "projects", ProjectSlug(projectRoot))
	return Partition{
		Root:     root,
		Repo:     filepath.Join(root, "team-repo"),
		Worktree: filepath.Join(root, "knowledge-wt"),
		Config:   filepath.Join(root, "config.yaml"),
		State:    filepath.Join(root, "state.json"),
	}
}

// Ensure creates the partition directory (the clone dir is created on demand).
func (p Partition) Ensure() error {
	return os.MkdirAll(p.Root, 0o755)
}

// RemoveAll deletes path and any children, clearing read-only bits first so
// directories containing git object/pack files (0444) remove cleanly on Windows.
func RemoveAll(path string) error {
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		return nil
	}
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			_ = os.Chmod(p, 0o755)
		} else {
			_ = os.Chmod(p, 0o644)
		}
		return nil
	})
	return os.RemoveAll(path)
}
