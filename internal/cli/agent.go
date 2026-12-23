package cli

import (
	"encoding/json"
	"os"
	"strings"

	"github.com/KotovN/ai-warehouse/internal/tool"
	"github.com/spf13/cobra"
)

// fallbackAgentEnvVars covers standalone CLI coding agents without a dedicated
// ToolSpec preset; IDE-specific variables live declaratively in ToolSpec.AgentEnv
// (built-in presets/*.yaml, ~/.ai-warehouse/tools/*.yaml, and <hub>/tools/*.yaml).
var fallbackAgentEnvVars = []string{
	"AIDER",
}

// truthyEnvVars force non-interactive behavior when set to a non-false value.
var truthyEnvVars = []string{
	"AIW_NON_INTERACTIVE",
	"CI",
	"GITHUB_ACTIONS",
}

// activeAgentEnvVars merges fallback agent env vars with those declared across
// built-in ToolSpec presets, ~/.ai-warehouse/tools/*.yaml, and (when attached)
// the active hub repo's tools/*.yaml directory.
func activeAgentEnvVars() []string {
	repoPath := ""
	if part, _, _, err := activeInstall(); err == nil {
		repoPath = part.Repo
	}
	vars := append([]string(nil), fallbackAgentEnvVars...)
	vars = append(vars, tool.AgentEnvVars(tool.DefaultExtraDirs(repoPath)...)...)
	return vars
}

// isJSON reports whether --json was requested on the command hierarchy.
func isJSON(cmd *cobra.Command) bool {
	if cmd == nil {
		return false
	}
	v, err := cmd.Flags().GetBool("json")
	if err == nil {
		return v
	}
	v, _ = cmd.InheritedFlags().GetBool("json")
	return v
}

// isNonInteractiveForced reports whether interactive prompts must be suppressed
// due to --json, --non-interactive, or an active AI agent / CI environment.
func isNonInteractiveForced(cmd *cobra.Command) bool {
	if isJSON(cmd) {
		return true
	}
	if cmd != nil {
		if v, err := cmd.Flags().GetBool("non-interactive"); err == nil && v {
			return true
		}
		if v, err := cmd.InheritedFlags().GetBool("non-interactive"); err == nil && v {
			return true
		}
	}
	for _, k := range truthyEnvVars {
		if isTruthyEnv(os.Getenv(k)) {
			return true
		}
	}
	for _, k := range activeAgentEnvVars() {
		if strings.TrimSpace(os.Getenv(k)) != "" {
			return true
		}
	}
	return false
}

func isTruthyEnv(v string) bool {
	s := strings.ToLower(strings.TrimSpace(v))
	return s != "" && s != "0" && s != "false" && s != "no"
}

// isInteractiveStdin reports whether cmd's input stream is an interactive terminal.
func isInteractiveStdin(cmd *cobra.Command) bool {
	f, ok := cmd.InOrStdin().(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

// canPrompt reports whether cmd may prompt on stdin. When explicitFlag is true
// (e.g. user passed --install-clis), redirected stdin is allowed unless
// non-interactive / JSON / agent mode is active.
func canPrompt(cmd *cobra.Command, explicitFlag bool) bool {
	if isNonInteractiveForced(cmd) {
		return false
	}
	if explicitFlag {
		return true
	}
	return isInteractiveStdin(cmd)
}

// writeJSONOut writes v as indented JSON to cmd's stdout.
func writeJSONOut(cmd *cobra.Command, v any) error {
	enc := json.NewEncoder(cmd.OutOrStdout())
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func nonNilSlice[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
