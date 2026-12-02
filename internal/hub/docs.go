package hub

import (
	"bufio"
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/KotovN/ai-warehouse/internal/config"
	"github.com/KotovN/ai-warehouse/internal/tool"
)

// LoadDocs walks docs/ in the hub repo and returns all shared knowledgebase
// files sorted by forward-slash relative path.
func LoadDocs(repoPath string) ([]tool.Doc, error) {
	docsRoot := filepath.Join(repoPath, "docs")
	if _, err := os.Stat(docsRoot); os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("stat docs: %w", err)
	}
	var docs []tool.Doc
	err := filepath.WalkDir(docsRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == docsRoot {
			return nil
		}
		if shouldSkipDocEntry(d.Name()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(docsRoot, path)
		if err != nil {
			return err
		}
		norm, err := config.NormalizeDocPath(rel)
		if err != nil {
			return err
		}
		docs = append(docs, tool.Doc{
			Path:    norm,
			Summary: extractDocSummary(path),
			SrcPath: path,
		})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read docs: %w", err)
	}
	sort.Slice(docs, func(i, j int) bool { return docs[i].Path < docs[j].Path })
	return docs, nil
}

// SyncDocs copies hub docs into the resolved local knowledgebase directory and
// prunes previously managed docs that were deleted from the hub or ignored.
func SyncDocs(root, scope string, res tool.Resources, prev []config.ManagedEntry, dryRun bool) (managed []config.ManagedEntry, pruned int, warnings []string, err error) {
	docsAbs, _, err := config.ResolveDocsDir(root, scope, res.Warehouse.DocsDir)
	if err != nil {
		return nil, 0, nil, err
	}
	for _, d := range res.Docs {
		dst := filepath.Join(docsAbs, filepath.FromSlash(d.Path))
		if !dryRun {
			if err := copyDocFile(d.SrcPath, dst); err != nil {
				return managed, pruned, warnings, fmt.Errorf("copy doc %s: %w", d.Path, err)
			}
		}
		managed = append(managed, config.ManagedEntry{
			Path:     dst,
			Kind:     "file",
			Resource: "doc:" + d.Path,
		})
	}
	if dryRun {
		return managed, 0, nil, nil
	}
	pruned, warnings = pruneStale(prev, managed)
	if pruned > 0 {
		pruneEmptyDocDirs(docsAbs)
	}
	return managed, pruned, warnings, nil
}

// ReadLocalDocs scans the resolved local knowledgebase directory and returns
// slash-separated relative path -> absolute file path.
func ReadLocalDocs(root, scope, configuredDocsDir string) (map[string]string, error) {
	docsAbs, _, err := config.ResolveDocsDir(root, scope, configuredDocsDir)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	if _, err := os.Stat(docsAbs); os.IsNotExist(err) {
		return out, nil
	} else if err != nil {
		return nil, err
	}
	err = filepath.WalkDir(docsAbs, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if path == docsAbs {
			return nil
		}
		if shouldSkipDocEntry(d.Name()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(docsAbs, path)
		if err != nil {
			return nil
		}
		norm, err := config.NormalizeDocPath(rel)
		if err != nil {
			return nil
		}
		out[norm] = path
		return nil
	})
	return out, err
}

// ListSyncedDocs returns sorted relative paths currently present in the local docs dir.
func ListSyncedDocs(root, scope, configuredDocsDir string) []string {
	m, err := ReadLocalDocs(root, scope, configuredDocsDir)
	if err != nil || len(m) == 0 {
		return nil
	}
	names := make([]string, 0, len(m))
	for k := range m {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

func copyDocFile(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	perm := info.Mode().Perm()
	if perm == 0 {
		perm = 0o644
	}
	return os.WriteFile(dst, b, perm)
}

func filesBytesEqual(a, b string) bool {
	ba, err := os.ReadFile(a)
	if err != nil {
		return false
	}
	bb, err := os.ReadFile(b)
	if err != nil {
		return false
	}
	return bytes.Equal(ba, bb)
}

func pruneEmptyDocDirs(docsAbs string) {
	if _, err := os.Stat(docsAbs); os.IsNotExist(err) {
		return
	}
	var dirs []string
	_ = filepath.WalkDir(docsAbs, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			dirs = append(dirs, path)
		}
		return nil
	})
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
	for _, d := range dirs {
		_ = os.Remove(d) // succeeds only if empty
	}
}

func shouldSkipDocEntry(name string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	switch strings.ToLower(name) {
	case "thumbs.db", "desktop.ini":
		return true
	}
	return false
}

// extractDocSummary pulls a concise 1-line summary from markdown/text files
// (YAML frontmatter description/title or first `# Heading`).
func extractDocSummary(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".md" && ext != ".mdx" && ext != ".txt" && ext != ".rst" {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	inFrontmatter := false
	lineNum := 0
	var title string
	for sc.Scan() && lineNum < 60 {
		lineNum++
		line := strings.TrimSpace(sc.Text())
		if lineNum == 1 && line == "---" {
			inFrontmatter = true
			continue
		}
		if inFrontmatter {
			if line == "---" {
				inFrontmatter = false
				continue
			}
			low := strings.ToLower(line)
			if strings.HasPrefix(low, "description:") {
				if v := cleanSummary(line[len("description:"):]); v != "" {
					return v
				}
			}
			if strings.HasPrefix(low, "title:") && title == "" {
				title = cleanSummary(line[len("title:"):])
			}
			continue
		}
		if strings.HasPrefix(line, "#") {
			if v := cleanSummary(strings.TrimLeft(line, "#")); v != "" {
				return v
			}
		}
	}
	return title
}

func cleanSummary(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, `"'`)
	s = strings.TrimSpace(s)
	if s == ">-" || s == ">" || s == "|" || s == "|-" {
		return ""
	}
	if len(s) > 100 {
		return strings.TrimSpace(s[:97]) + "..."
	}
	return s
}
