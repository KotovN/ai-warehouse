package cli

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/KotovN/ai-warehouse/internal/config"
	"github.com/KotovN/ai-warehouse/internal/hub"
	"github.com/KotovN/ai-warehouse/internal/tool"
	"github.com/spf13/cobra"
)

type toolInventoryJSON struct {
	ID         string   `json:"id"`
	Skills     []string `json:"skills"`
	Rules      []string `json:"rules"`
	MCPServers []string `json:"mcpServers"`
	HooksSet   bool     `json:"hooksSet"`
}

type docsInventoryJSON struct {
	Dir      string   `json:"dir"`
	Synced   []string `json:"synced"`
	HubTotal int      `json:"hubTotal"`
	Ignored  int      `json:"ignored"`
}

// runList prints an inventory across tools, optionally filtered by resource type.
func runList(cmd *cobra.Command, args []string) error {
	filter := ""
	if len(args) > 0 {
		filter = args[0]
		if !config.IsResourceType(filter) {
			return fmt.Errorf("unknown resource type %q, want one of: %v", filter, config.ResourceTypes)
		}
	}
	part, root, cfg, err := activeInstall()
	if err != nil {
		return err
	}
	asJSON := isJSON(cmd)
	out := cmd.OutOrStdout()
	adapters, err := tool.LoadAdapters(root, cfg.Scope, tool.DefaultExtraDirs(part.Repo)...)
	if err != nil {
		return err
	}
	var toolItems []toolInventoryJSON
	for _, a := range adapters {
		if !isToolSelected(cfg.Tools, a.ID()) {
			continue
		}
		if len(cfg.Tools) == 0 && !a.Detect() {
			continue
		}
		inv, err := a.Inventory()
		if err != nil {
			return fmt.Errorf("%s inventory: %w", a.ID(), err)
		}
		toolItems = append(toolItems, toolInventoryJSON{
			ID:         a.ID(),
			Skills:     nonNilSlice(inv.Skills),
			Rules:      nonNilSlice(inv.Rules),
			MCPServers: nonNilSlice(inv.Servers),
			HooksSet:   inv.HooksSet,
		})
		if !asJSON {
			if filter == "" || filter == "skills" {
				fmt.Fprintf(out, "%-12s skills: %v\n", a.ID(), inv.Skills)
			}
			if filter == "" || filter == "rules" {
				fmt.Fprintf(out, "%-12s rules: %v\n", a.ID(), inv.Rules)
			}
			if filter == "" || filter == "mcp" {
				fmt.Fprintf(out, "%-12s mcp servers: %v\n", a.ID(), inv.Servers)
			}
			if filter == "" || filter == "hooks" {
				fmt.Fprintf(out, "%-12s session-start hook: %v\n", a.ID(), inv.HooksSet)
			}
		}
	}
	res, err := hub.BuildResources(part.Repo)
	if err != nil {
		return err
	}

	statuses := hub.InspectClisWithIgnore(res.Clis, runtime.GOOS, cfg.Ignore)
	cliItems := make([]cliJSONItem, 0, len(statuses))
	var missing []string
	ignoredCount := 0
	for _, s := range statuses {
		cliItems = append(cliItems, toCliJSONItem(s))
		if s.Ignored {
			ignoredCount++
			continue
		}
		if !s.Installed {
			missing = append(missing, s.Name)
		}
	}

	_, displayDir, _ := config.ResolveDocsDir(root, cfg.Scope, res.Warehouse.DocsDir)
	synced := hub.ListSyncedDocs(root, cfg.Scope, res.Warehouse.DocsDir)
	ignoredDocs := 0
	for _, d := range res.Docs {
		if config.IsIgnored(cfg.Ignore, "doc", d.Path) {
			ignoredDocs++
		}
	}

	if asJSON {
		payload := map[string]any{"filter": filter}
		if filter == "" || filter == "skills" || filter == "rules" || filter == "mcp" || filter == "hooks" {
			payload["tools"] = nonNilSlice(toolItems)
		}
		if filter == "" || filter == "clis" {
			payload["clis"] = cliItems
			payload["missingClis"] = nonNilSlice(missing)
		}
		if filter == "" || filter == "docs" {
			payload["docs"] = docsInventoryJSON{
				Dir:      displayDir,
				Synced:   nonNilSlice(synced),
				HubTotal: len(res.Docs),
				Ignored:  ignoredDocs,
			}
		}
		return writeJSONOut(cmd, payload)
	}

	if filter == "" || filter == "clis" {
		if ignoredCount > 0 {
			fmt.Fprintf(out, "%-12s missing clis: %v (%d total, %d ignored)\n", "cli", missing, len(statuses), ignoredCount)
		} else {
			fmt.Fprintf(out, "%-12s missing clis: %v (%d total)\n", "cli", missing, len(statuses))
		}
	}
	if filter == "" || filter == "docs" {
		if ignoredDocs > 0 {
			fmt.Fprintf(out, "%-12s docs (%s): %v (%d in hub, %d ignored)\n", "docs", displayDir, synced, len(res.Docs), ignoredDocs)
		} else {
			fmt.Fprintf(out, "%-12s docs (%s): %v (%d in hub)\n", "docs", displayDir, synced, len(res.Docs))
		}
	}
	return nil
}

func isToolSelected(configured []string, id string) bool {
	if len(configured) == 0 {
		return true
	}
	for _, t := range configured {
		if strings.EqualFold(strings.TrimSpace(t), id) {
			return true
		}
	}
	return false
}
