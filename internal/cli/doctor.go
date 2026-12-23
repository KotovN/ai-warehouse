package cli

import (
	"fmt"

	"github.com/KotovN/ai-warehouse/internal/config"
	"github.com/KotovN/ai-warehouse/internal/doctor"
	"github.com/KotovN/ai-warehouse/internal/hub"
	"github.com/spf13/cobra"
)

// runDoctor prints diagnostic checks; exits non-zero when any check fails.
func runDoctor(cmd *cobra.Command) error {
	part, root, cfg, _ := activeInstall()
	checks := doctor.Run(root, cfg, part)
	failed := countFailed(checks)
	if isJSON(cmd) {
		var hints []string
		for _, c := range checks {
			if !c.OK {
				hints = append(hints, fmt.Sprintf("%s: %s", c.Name, c.Detail))
			}
		}
		if err := writeJSONOut(cmd, map[string]any{
			"ok":          failed == 0,
			"failedCount": failed,
			"checks":      nonNilSlice(checks),
			"hints":       nonNilSlice(hints),
		}); err != nil {
			return err
		}
	} else {
		out := cmd.OutOrStdout()
		for _, c := range checks {
			mark := "ok  "
			if !c.OK {
				mark = "FAIL"
			}
			fmt.Fprintf(out, "%-20s %s  %s\n", c.Name, mark, c.Detail)
		}
	}
	if failed > 0 {
		return fmt.Errorf("doctor found %d failing check(s)", failed)
	}
	return nil
}

func countFailed(checks []doctor.Check) int {
	n := 0
	for _, c := range checks {
		if !c.OK {
			n++
		}
	}
	return n
}

// runStatus shows local vs hub diff and sync state.
func runStatus(cmd *cobra.Command) error {
	part, root, cfg, err := activeInstall()
	if err != nil {
		return err
	}
	st, stErr := config.LoadState(part.State)
	checks := doctor.Run(root, cfg, part)
	failed := countFailed(checks)
	items, err := hub.DiffLocalWithIgnore(root, cfg.Scope, part.Repo, "", cfg.Ignore)
	if err != nil {
		return err
	}
	var added, edited []string
	jsonItems := make([]diffJSONItem, 0, len(items))
	for _, it := range items {
		if it.Status == "added" {
			added = append(added, it.ID())
		} else {
			edited = append(edited, it.ID())
		}
		jsonItems = append(jsonItems, diffJSONItem{
			ID:     it.ID(),
			Kind:   it.Kind,
			Name:   it.Name,
			Status: it.Status,
			Source: it.Source,
		})
	}

	if isJSON(cmd) {
		var hints []string
		if len(jsonItems) > 0 {
			hints = append(hints, "Run 'aiw push <item...>' to share selected changes via PR.")
		}
		if failed > 0 {
			hints = append(hints, "Run 'aiw doctor --json' to inspect failing diagnostic checks.")
		}
		return writeJSONOut(cmd, map[string]any{
			"hub":       cfg.Repo,
			"scope":     or(cfg.Scope, "user"),
			"root":      root,
			"tools":     nonNilSlice(cfg.Tools),
			"autoTools": len(cfg.Tools) == 0,
			"ignored":   nonNilSlice(cfg.Ignore),
			"lastPull":  st.LastPull,
			"revision":  st.Revision,
			"doctor": map[string]any{
				"ok":     failed == 0,
				"passed": len(checks) - failed,
				"failed": failed,
				"total":  len(checks),
			},
			"toShare": map[string]any{
				"added":  nonNilSlice(added),
				"edited": nonNilSlice(edited),
				"items":  jsonItems,
			},
			"hints": nonNilSlice(hints),
		})
	}

	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "hub:       %s\n", cfg.Repo)
	fmt.Fprintf(out, "scope:     %s (%s)\n", or(cfg.Scope, "user"), root)
	fmt.Fprintf(out, "tools:     %v\n", orAuto(cfg.Tools))
	if len(cfg.Ignore) > 0 {
		fmt.Fprintf(out, "ignored:   %v\n", cfg.Ignore)
	}
	if stErr == nil {
		rev := or(st.Revision, "none")
		if len(rev) > 8 {
			rev = rev[:8]
		}
		fmt.Fprintf(out, "last pull: %s (hub @ %s)\n", or(st.LastPull, "never"), rev)
	} else {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: unable to read state.json: %v\n", stErr)
	}
	fmt.Fprintf(out, "doctor:    %d/%d checks ok\n", len(checks)-failed, len(checks))
	fmt.Fprintf(out, "to share:  %d added, %d edited (aiw push --dry-run for details)\n", len(added), len(edited))
	if len(added) > 0 {
		fmt.Fprintf(out, "  added:   %v\n", added)
	}
	if len(edited) > 0 {
		fmt.Fprintf(out, "  edited:  %v\n", edited)
	}
	return nil
}

func or(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func orAuto(tools []string) string {
	if len(tools) == 0 {
		return "auto (all detected)"
	}
	return fmt.Sprintf("%v", tools)
}
