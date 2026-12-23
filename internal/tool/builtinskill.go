package tool

import (
	"bytes"
	_ "embed"
	"os"
	"path/filepath"
)

// BuiltinSkillName is the self-teaching skill automatically installed into
// every active tool that supports skills so AI agents know how to use aiw.
const BuiltinSkillName = "ai-warehouse"

//go:embed builtinskill/SKILL.md
var builtinSkillMD []byte

// BuiltinSkillContent returns the embedded SKILL.md bytes for ai-warehouse.
func BuiltinSkillContent() []byte {
	return append([]byte(nil), builtinSkillMD...)
}

// InstallBuiltinSkill writes the embedded ai-warehouse SKILL.md into skillsDir/ai-warehouse/SKILL.md.
func InstallBuiltinSkill(skillsDir string) (string, error) {
	dstDir := filepath.Join(skillsDir, BuiltinSkillName)
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dstDir, "SKILL.md"), builtinSkillMD, 0o644); err != nil {
		return "", err
	}
	return dstDir, nil
}

// IsUnmodifiedBuiltinSkill reports whether dir contains only the exact embedded
// ai-warehouse SKILL.md, so status/push never treat the auto-installed skill as
// a user-created local addition.
func IsUnmodifiedBuiltinSkill(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		return false
	}
	if entries[0].IsDir() || entries[0].Name() != "SKILL.md" {
		return false
	}
	b, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	if err != nil {
		return false
	}
	return bytes.Equal(bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")), bytes.ReplaceAll(builtinSkillMD, []byte("\r\n"), []byte("\n")))
}
