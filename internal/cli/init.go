package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/KotovN/ai-warehouse/internal/config"
	"github.com/KotovN/ai-warehouse/internal/hub"
	"github.com/KotovN/ai-warehouse/internal/provider"
	"github.com/KotovN/ai-warehouse/internal/tool"
	"github.com/spf13/cobra"
)

type syncJSONOutput struct {
	Action      string        `json:"action"`
	DryRun      bool          `json:"dryRun"`
	Repo        string        `json:"repo"`
	Scope       string        `json:"scope"`
	Root        string        `json:"root"`
	Installed   []string      `json:"installed"`
	Skipped     []string      `json:"skipped"`
	DocsSynced  int           `json:"docsSynced"`
	DocsDir     string        `json:"docsDir,omitempty"`
	Pruned      int           `json:"pruned"`
	MissingClis []cliJSONItem `json:"missingClis"`
	Warnings    []string      `json:"warnings"`
	Hints       []string      `json:"hints"`
}

func runInit(cmd *cobra.Command, args []string, scope, tools string, force, noPrompt, autoYes bool) error {
	if len(args) == 0 {
		return errors.New("usage: aiw init <repo-url>")
	}
	if scope != "user" && scope != "project" {
		return fmt.Errorf("invalid scope %q: want user|project", scope)
	}
	root, err := initRoot(scope)
	if err != nil {
		return err
	}
	part := config.PartitionFor(root)
	if err := part.Ensure(); err != nil {
		return err
	}

	prevCfg, _ := config.Load(part.Config)
	asJSON := isJSON(cmd)

	repoURL := strings.TrimSpace(args[0])
	needClone := false
	if _, err := os.Stat(part.Repo); os.IsNotExist(err) {
		needClone = true
	} else if force {
		needClone = true
	} else if existing := provider.RemoteURL(part.Repo); existing != "" && existing != repoURL {
		needClone = true
	}
	if needClone {
		if err := config.RemoveAll(part.Repo); err != nil {
			return fmt.Errorf("clean existing clone: %w", err)
		}
		repo, err := provider.New(repoURL)
		if err != nil {
			return err
		}
		if !asJSON {
			fmt.Fprintln(cmd.OutOrStdout(), "Cloning", repoURL, "->", part.Repo)
		}
		if err := repo.Clone(part.Repo); err != nil {
			return fmt.Errorf("clone: %w", err)
		}
	}

	selectedTools := splitCSV(tools)
	if len(selectedTools) > 0 {
		if err := validateTools(root, scope, part.Repo, selectedTools); err != nil {
			return err
		}
	}

	cfg := config.LocalConfig{
		Repo:     repoURL,
		Username: prevCfg.Username,
		Scope:    scope,
		Tools:    selectedTools,
		Ignore:   prevCfg.Ignore,
	}
	if scope == "project" {
		cfg.ProjectRoot = root
	}
	if err := config.Save(part.Config, cfg); err != nil {
		return err
	}
	report, err := hub.Syncer{
		Root:      root,
		Scope:     scope,
		RepoPath:  part.Repo,
		Partition: part,
		Tools:     cfg.Tools,
		Ignore:    cfg.Ignore,
	}.Pull(false)
	if err != nil {
		return err
	}
	missing := missingNonIgnoredClis(report.CliDetails)
	shouldPrompt := !noPrompt && len(missing) > 0 && (autoYes || canPrompt(cmd, false))
	if asJSON {
		if autoYes && !noPrompt && len(missing) > 0 {
			if _, _, err := executeCliInstallBatch(cmd, part, &cfg, missing, false, true); err != nil {
				return err
			}
			// Refresh missing CLI status after --yes installation.
			res, _ := hub.BuildResources(part.Repo)
			report.CliDetails = hub.InspectClisWithIgnore(res.Clis, currentGOOS(), cfg.Ignore)
			missing = missingNonIgnoredClis(report.CliDetails)
		}
		return writeJSONOut(cmd, buildSyncJSON("init", false, cfg.Repo, scope, root, report, missing))
	}
	printReport(cmd.OutOrStdout(), cmd.ErrOrStderr(), report, !shouldPrompt)
	if shouldPrompt {
		if _, _, err := promptAndInstallClis(cmd, part, &cfg, missing, false, autoYes); err != nil {
			return err
		}
	}
	return nil
}

func validateTools(root, scope, repoPath string, requested []string) error {
	adapters, err := tool.LoadAdapters(root, scope, tool.DefaultExtraDirs(repoPath)...)
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for _, a := range adapters {
		known[a.ID()] = true
	}
	var unknown []string
	for _, t := range requested {
		if !known[strings.ToLower(t)] {
			unknown = append(unknown, t)
		}
	}
	if len(unknown) > 0 {
		return fmt.Errorf("unknown tool(s): %s (available: %s)", strings.Join(unknown, ", "), strings.Join(tool.ValidIDs(adapters), ", "))
	}
	return nil
}

func runPull(cmd *cobra.Command, dryRun, quiet, installClis, noPrompt, autoYes bool) error {
	part, root, cfg, err := activeInstall()
	if err != nil {
		return err
	}
	report, err := hub.Syncer{
		Root:      root,
		Scope:     cfg.Scope,
		RepoPath:  part.Repo,
		Partition: part,
		Tools:     cfg.Tools,
		Ignore:    cfg.Ignore,
	}.Pull(dryRun)
	if err != nil {
		return err
	}
	asJSON := isJSON(cmd)
	missing := missingNonIgnoredClis(report.CliDetails)
	if asJSON {
		if !dryRun && !noPrompt && autoYes && len(missing) > 0 {
			if _, _, err := executeCliInstallBatch(cmd, part, &cfg, missing, false, true); err != nil {
				return err
			}
			res, _ := hub.BuildResources(part.Repo)
			report.CliDetails = hub.InspectClisWithIgnore(res.Clis, currentGOOS(), cfg.Ignore)
			missing = missingNonIgnoredClis(report.CliDetails)
		}
		return writeJSONOut(cmd, buildSyncJSON("pull", dryRun, cfg.Repo, or(cfg.Scope, "user"), root, report, missing))
	}

	shouldPrompt := !dryRun && !quiet && !noPrompt && len(missing) > 0 && (autoYes || canPrompt(cmd, installClis))
	if !quiet {
		if dryRun {
			fmt.Fprintln(cmd.OutOrStdout(), "dry run — no changes written")
		}
		printReport(cmd.OutOrStdout(), cmd.ErrOrStderr(), report, !shouldPrompt)
	}
	if shouldPrompt {
		if _, _, err := promptAndInstallClis(cmd, part, &cfg, missing, false, autoYes); err != nil {
			return err
		}
	}
	return nil
}

func buildSyncJSON(action string, dryRun bool, repo, scope, root string, r hub.Report, missing []hub.CliStatus) syncJSONOutput {
	missingItems := make([]cliJSONItem, 0, len(missing))
	for _, c := range missing {
		missingItems = append(missingItems, toCliJSONItem(c))
	}
	var hints []string
	if len(missingItems) > 0 {
		hints = append(hints, "Run 'aiw cli install --yes' to install missing CLIs or 'aiw ignore add cli:<name>' to ignore them.")
	}
	return syncJSONOutput{
		Action:      action,
		DryRun:      dryRun,
		Repo:        repo,
		Scope:       scope,
		Root:        root,
		Installed:   nonNilSlice(r.Installed),
		Skipped:     nonNilSlice(r.Skipped),
		DocsSynced:  r.DocsSynced,
		DocsDir:     r.DocsDir,
		Pruned:      r.Pruned,
		MissingClis: missingItems,
		Warnings:    nonNilSlice(r.Warnings),
		Hints:       nonNilSlice(hints),
	}
}

func missingNonIgnoredClis(details []hub.CliStatus) []hub.CliStatus {
	var missing []hub.CliStatus
	for _, c := range details {
		if !c.Installed && !c.Ignored {
			missing = append(missing, c)
		}
	}
	return missing
}

func printReport(out, errOut io.Writer, r hub.Report, showMissingClis bool) {
	for _, w := range r.Warnings {
		fmt.Fprintln(errOut, "warning:", w)
	}
	fmt.Fprintln(out, "installed:", strings.Join(r.Installed, ", "))
	if r.DocsSynced > 0 {
		fmt.Fprintf(out, "docs: %d synced (%s)\n", r.DocsSynced, r.DocsDir)
	}
	if r.Pruned > 0 {
		fmt.Fprintf(out, "pruned: %d removed hub resource(s)\n", r.Pruned)
	}
	if len(r.Skipped) > 0 {
		fmt.Fprintln(out, "skipped (tool not detected):", strings.Join(r.Skipped, ", "))
	}
	if showMissingClis && len(r.MissingClis) > 0 {
		fmt.Fprintln(out, "missing CLIs:")
		for _, c := range r.CliDetails {
			if c.Installed || c.Ignored {
				continue
			}
			line := "  - " + c.Name
			if c.InstallCmd != "" {
				line += ": " + c.InstallCmd
			}
			if c.URL != "" {
				line += " (" + c.URL + ")"
			}
			fmt.Fprintln(out, line)
		}
		fmt.Fprintln(out, "  run 'aiw cli install' to install missing CLIs (or 'aiw ignore add cli:<name>')")
	}
}
