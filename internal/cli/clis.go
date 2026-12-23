package cli

import (
	"bufio"
	"fmt"
	"io"
	"runtime"
	"strings"

	"github.com/KotovN/ai-warehouse/internal/config"
	"github.com/KotovN/ai-warehouse/internal/hub"
	"github.com/KotovN/ai-warehouse/internal/provider"
	"github.com/spf13/cobra"
)

type cliAddOpts struct {
	check            string
	url              string
	installDefault   string
	installWindows   string
	installDarwin    string
	installLinux     string
	uninstallDefault string
	uninstallWindows string
	uninstallDarwin  string
	uninstallLinux   string
	dryRun           bool
}

type cliJSONItem struct {
	Name      string `json:"name"`
	Status    string `json:"status"` // ok | missing | ignored
	Installed bool   `json:"installed"`
	Ignored   bool   `json:"ignored"`
	Check     string `json:"check,omitempty"`
	Install   string `json:"install,omitempty"`
	Uninstall string `json:"uninstall,omitempty"`
	URL       string `json:"url,omitempty"`
}

func currentGOOS() string { return runtime.GOOS }

func toCliJSONItem(c hub.CliStatus) cliJSONItem {
	status := "ok"
	switch {
	case c.Ignored:
		status = "ignored"
	case !c.Installed:
		status = "missing"
	}
	return cliJSONItem{
		Name:      c.Name,
		Status:    status,
		Installed: c.Installed,
		Ignored:   c.Ignored,
		Check:     c.Check,
		Install:   c.InstallCmd,
		Uninstall: c.UninstallCmd,
		URL:       c.URL,
	}
}

func runCliList(cmd *cobra.Command, _ []string) error {
	part, _, cfg, err := activeInstall()
	if err != nil {
		return err
	}
	res, err := hub.BuildResources(part.Repo)
	if err != nil {
		return err
	}
	items := hub.InspectClisWithIgnore(res.Clis, runtime.GOOS, cfg.Ignore)
	if isJSON(cmd) {
		jsonItems := make([]cliJSONItem, 0, len(items))
		for _, c := range items {
			jsonItems = append(jsonItems, toCliJSONItem(c))
		}
		return writeJSONOut(cmd, map[string]any{"clis": jsonItems})
	}
	if len(items) == 0 {
		fmt.Fprintln(cmd.OutOrStdout(), "no CLIs registered in clis/clis.yaml")
		return nil
	}
	for _, c := range items {
		mark := "ok     "
		switch {
		case c.Ignored:
			mark = "ignored"
		case !c.Installed:
			mark = "missing"
		}
		detail := c.InstallCmd
		if detail == "" {
			detail = "(no install command for " + runtime.GOOS + ")"
		}
		if c.URL != "" {
			detail += "  [" + c.URL + "]"
		}
		fmt.Fprintf(cmd.OutOrStdout(), "%-16s %s  %s\n", c.Name, mark, detail)
	}
	return nil
}

func runCliInstall(cmd *cobra.Command, args []string, dryRun, autoYes bool) error {
	part, _, cfg, err := activeInstall()
	if err != nil {
		return err
	}
	res, err := hub.BuildResources(part.Repo)
	if err != nil {
		return err
	}
	all := hub.InspectClisWithIgnore(res.Clis, runtime.GOOS, cfg.Ignore)
	byName := map[string]hub.CliStatus{}
	for _, c := range all {
		byName[c.Name] = c
	}

	var targets []hub.CliStatus
	if len(args) > 0 {
		for _, name := range args {
			c, ok := byName[name]
			if !ok {
				return fmt.Errorf("unknown CLI %q in clis/clis.yaml", name)
			}
			targets = append(targets, c)
		}
	} else {
		for _, c := range all {
			if !c.Installed && !c.Ignored {
				targets = append(targets, c)
			}
		}
	}
	asJSON := isJSON(cmd)
	if len(targets) == 0 {
		if asJSON {
			return writeJSONOut(cmd, map[string]any{
				"dryRun":    dryRun,
				"installed": []string{},
				"skipped":   []string{},
				"hints":     []string{},
			})
		}
		fmt.Fprintln(cmd.OutOrStdout(), "all required CLIs are already installed")
		return nil
	}
	if !dryRun && !autoYes && !canPrompt(cmd, false) {
		return fmt.Errorf("non-interactive mode: refusing to prompt for CLI installation; re-run with --yes to confirm or --dry-run to preview")
	}

	var installed, skipped []string
	if asJSON {
		installed, skipped, err = executeCliInstallBatch(cmd, part, &cfg, targets, dryRun, autoYes)
		if err != nil {
			return err
		}
		planned := make([]cliJSONItem, 0, len(targets))
		for _, t := range targets {
			planned = append(planned, toCliJSONItem(t))
		}
		return writeJSONOut(cmd, map[string]any{
			"dryRun":    dryRun,
			"targets":   planned,
			"installed": nonNilSlice(installed),
			"skipped":   nonNilSlice(skipped),
			"hints":     []string{},
		})
	}
	_, _, err = promptAndInstallClis(cmd, part, &cfg, targets, dryRun, autoYes)
	return err
}

// executeCliInstallBatch runs non-interactive (--yes or --dry-run) CLI installs
// while keeping stdout clean when --json is active.
func executeCliInstallBatch(cmd *cobra.Command, _ config.Partition, _ *config.LocalConfig, targets []hub.CliStatus, dryRun, autoYes bool) (installed, skipped []string, err error) {
	for _, c := range targets {
		if dryRun || !autoYes || c.InstallCmd == "" {
			skipped = append(skipped, c.Name)
			continue
		}
		if err := hub.InstallCli(c, cmd.ErrOrStderr(), cmd.ErrOrStderr()); err != nil {
			return installed, skipped, err
		}
		installed = append(installed, c.Name)
	}
	return installed, skipped, nil
}

// promptAndInstallClis walks through missing CLIs offering [i]nstall, [s]kip,
// or [g] ignore (persisting cli:<name> to config.yaml's ignore list).
func promptAndInstallClis(cmd *cobra.Command, part config.Partition, cfg *config.LocalConfig, targets []hub.CliStatus, dryRun, autoYes bool) (installed, skipped []string, err error) {
	reader := bufio.NewReader(cmd.InOrStdin())
	out := cmd.OutOrStdout()
	var procOut io.Writer = out
	if isJSON(cmd) {
		procOut = cmd.ErrOrStderr()
	}
	for _, c := range targets {
		if dryRun {
			if c.InstallCmd == "" {
				if c.URL != "" {
					fmt.Fprintf(out, "[dry-run] %s: no install command for %s — see %s\n", c.Name, runtime.GOOS, c.URL)
				} else {
					fmt.Fprintf(out, "[dry-run] %s: no install command for %s\n", c.Name, runtime.GOOS)
				}
			} else {
				fmt.Fprintf(out, "[dry-run] %s: %s\n", c.Name, c.InstallCmd)
			}
			skipped = append(skipped, c.Name)
			continue
		}

		action := "skip"
		if autoYes {
			if c.InstallCmd != "" {
				action = "install"
			} else {
				if c.URL != "" {
					fmt.Fprintf(out, "%s: no install command for %s — download at %s\n", c.Name, runtime.GOOS, c.URL)
				} else {
					fmt.Fprintf(out, "%s: no install command configured for %s\n", c.Name, runtime.GOOS)
				}
				skipped = append(skipped, c.Name)
				continue
			}
		} else {
			fmt.Fprintf(out, "\nMissing CLI: %s\n", c.Name)
			if c.Check != "" {
				fmt.Fprintf(out, "  check:   %s\n", c.Check)
			}
			if c.InstallCmd != "" {
				fmt.Fprintf(out, "  install: %s\n", c.InstallCmd)
			} else {
				fmt.Fprintf(out, "  install: (not configured for %s)\n", runtime.GOOS)
			}
			if c.URL != "" {
				fmt.Fprintf(out, "  url:     %s\n", c.URL)
			}
			if c.InstallCmd != "" {
				fmt.Fprint(out, "Action: [i]nstall, [s]kip, [g] ignore (don't ask again)? [s]: ")
			} else {
				fmt.Fprint(out, "Action: [s]kip, [g] ignore (don't ask again)? [s]: ")
			}
			line, _ := reader.ReadString('\n')
			ans := strings.ToLower(strings.TrimSpace(line))
			switch ans {
			case "i", "install", "y", "yes":
				if c.InstallCmd != "" {
					action = "install"
				} else {
					fmt.Fprintf(out, "%s: no install command for %s — skipping\n", c.Name, runtime.GOOS)
				}
			case "g", "ignore", "never":
				action = "ignore"
			default:
				action = "skip"
			}
		}

		switch action {
		case "install":
			fmt.Fprintf(out, "Installing %s: %s\n", c.Name, c.InstallCmd)
			if err := hub.InstallCli(c, procOut, cmd.ErrOrStderr()); err != nil {
				return installed, skipped, err
			}
			installed = append(installed, c.Name)
			if c.Check != "" && !hub.VerifyCli(c.Check) {
				fmt.Fprintf(out, "installed %s (if '%s' is not found yet, open a new terminal to refresh PATH)\n", c.Name, c.Check)
			} else {
				fmt.Fprintf(out, "installed %s\n", c.Name)
			}
		case "ignore":
			updated, _, err := config.AddIgnore(cfg.Ignore, "cli:"+c.Name)
			if err != nil {
				return installed, skipped, err
			}
			cfg.Ignore = updated
			if err := config.Save(part.Config, *cfg); err != nil {
				return installed, skipped, err
			}
			skipped = append(skipped, c.Name)
			fmt.Fprintf(out, "ignored cli:%s (won't ask again; run 'aiw ignore remove cli:%s' to restore)\n", c.Name, c.Name)
		default:
			skipped = append(skipped, c.Name)
			fmt.Fprintf(out, "skipped %s\n", c.Name)
		}
	}
	return installed, skipped, nil
}

func buildCliInstall(def, win, darwin, linux string) config.CliInstall {
	inst := config.CliInstall{Default: strings.TrimSpace(def)}
	byOS := map[string]string{}
	if v := strings.TrimSpace(win); v != "" {
		byOS["windows"] = v
	}
	if v := strings.TrimSpace(darwin); v != "" {
		byOS["darwin"] = v
	}
	if v := strings.TrimSpace(linux); v != "" {
		byOS["linux"] = v
	}
	if len(byOS) > 0 {
		if inst.Default != "" {
			byOS["default"] = inst.Default
			inst.Default = ""
		}
		inst.ByOS = byOS
	}
	return inst
}

func runCliAdd(cmd *cobra.Command, name string, opts cliAddOpts) error {
	if strings.TrimSpace(opts.check) == "" {
		return fmt.Errorf("--check is required (e.g. --check \"%s --version\")", name)
	}
	inst := buildCliInstall(opts.installDefault, opts.installWindows, opts.installDarwin, opts.installLinux)
	uninst := buildCliInstall(opts.uninstallDefault, opts.uninstallWindows, opts.uninstallDarwin, opts.uninstallLinux)
	if inst.IsZero() && strings.TrimSpace(opts.url) == "" {
		return fmt.Errorf("specify at least one of --install, --install-windows/--install-darwin/--install-linux, or --url")
	}

	part, root, cfg, err := activeInstall()
	if err != nil {
		return err
	}
	repo, err := provider.New(cfg.Repo)
	if err != nil {
		return err
	}
	var reviewers []string
	if w, err := config.LoadWarehouse(part.Repo); err == nil {
		reviewers = w.Reviewers
	}
	pusher := hub.Pusher{
		Root:      root,
		Scope:     cfg.Scope,
		Partition: part,
		Repo:      repo,
		Username:  username(cfg),
		Reviewers: reviewers,
		Ignore:    cfg.Ignore,
	}
	report, err := pusher.AddCli(name, config.CliTool{
		Check:     strings.TrimSpace(opts.check),
		URL:       strings.TrimSpace(opts.url),
		Install:   inst,
		Uninstall: uninst,
	}, opts.dryRun)
	return handlePushResult(cmd, report, err, opts.dryRun)
}
