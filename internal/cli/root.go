// Package cli wires hat's commands.
package cli

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mdeterman/hat/internal/config"
	"github.com/mdeterman/hat/internal/envx"
	"github.com/mdeterman/hat/internal/provider"
	"github.com/mdeterman/hat/internal/shell"
	"github.com/mdeterman/hat/internal/ui"
)

type app struct {
	cfgPath string
	print   bool
	version string
}

// exitError carries a child process's exit code out of Execute.
type exitError struct{ code int }

func (e exitError) Error() string { return fmt.Sprintf("exit status %d", e.code) }

// Execute runs hat and returns the process exit code.
func Execute(version string) int {
	a := &app{version: version}
	root := &cobra.Command{
		Use:   "hat [org]",
		Short: "Switch this shell between orgs: kube, Claude, GitHub, GitLab, cloud CLIs, git identity",
		Long: `hat switches the current shell's tools to one org's accounts by
setting environment variables (KUBECONFIG, CLAUDE_CONFIG_DIR, GH_CONFIG_DIR,
...). Each shell can be in a different org, and cd-ing into an org's folder
switches automatically.

With no argument it shows a picker. Set up the shell hook first:

  eval "$(hat init zsh)"     # in ~/.zshrc`,
		Version:           version,
		Args:              cobra.MaximumNArgs(1),
		SilenceUsage:      true,
		SilenceErrors:     true,
		ValidArgsFunction: a.completeOrgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := a.load()
			if err != nil {
				return err
			}
			var org *config.Org
			if len(args) == 0 {
				org, err = ui.Pick(cfg, os.Getenv(envx.OrgKey))
				if err != nil {
					return err
				}
			} else if org, err = findOrg(cfg, args[0]); err != nil {
				return err
			}
			return a.activate(cfg, org)
		},
	}
	root.PersistentFlags().StringVar(&a.cfgPath, "config", "", "config file (default $HAT_CONFIG or ~/.config/hat/config.yaml)")
	root.PersistentFlags().BoolVar(&a.print, "print", false, "print the shell code instead of handing it to the shell hook")

	root.AddCommand(
		a.useCmd(), a.offCmd(), a.currentCmd(), a.listCmd(), a.promptCmd(),
		a.doctorCmd(), a.loginCmd(), a.kubeCmd(), a.execCmd(),
		a.initCmd(), a.configCmd(), a.updateCmd(), a.autoCmd(),
	)

	err := root.Execute()
	var ee exitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &ee):
		return ee.code
	case errors.Is(err, ui.ErrAborted):
		return 130
	default:
		fmt.Fprintln(os.Stderr, ui.Red.Render("hat:"), err)
		return 1
	}
}

func (a *app) load() (*config.Config, error) { return config.Load(a.cfgPath) }

func findOrg(cfg *config.Config, name string) (*config.Org, error) {
	if o := cfg.Find(name); o != nil {
		return o, nil
	}
	return nil, fmt.Errorf("unknown org %q (have: %s)", name, strings.Join(cfg.Names(), ", "))
}

// completeOrgs completes one org name (for commands that take one).
func (a *app) completeOrgs(cmd *cobra.Command, args []string, s string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return a.completeMoreOrgs(cmd, args, s)
}

// completeMoreOrgs completes org names not already on the line.
func (a *app) completeMoreOrgs(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	cfg, err := a.load()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	out := []string{}
	for _, o := range cfg.Orgs {
		if !containsFold(args, o.Name) {
			out = append(out, o.Name+"\t"+o.Description)
		}
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}

func containsFold(list []string, s string) bool {
	for _, v := range list {
		if strings.EqualFold(v, s) {
			return true
		}
	}
	return false
}

// activate prepares the org and hands the shell the changes to enter it.
func (a *app) activate(cfg *config.Config, org *config.Org) error {
	c := provider.NewCtx(cfg, org)
	for _, err := range c.Prepare() {
		fmt.Fprintln(os.Stderr, ui.Amber.Render("hat: warning:"), err)
	}
	if err := a.emit(c.Changes()); err != nil {
		return err
	}
	announce(c)
	return nil
}

// emit writes shell code to the hook's eval file (or stdout with --print).
func (a *app) emit(changes []envx.Change) error {
	if a.print {
		return shell.Write(os.Stdout, changes)
	}
	path := os.Getenv(shell.EvalFileVar)
	if path == "" {
		return errors.New(`the shell hook isn't loaded, so hat can't change this shell.
Add to ~/.zshrc:   eval "$(hat init zsh)"
or run:            eval "$(hat --print <org>)"`)
	}
	// The path comes from the hat shell function's own mktemp.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0) //nolint:gosec // see above
	if err != nil {
		return err
	}
	defer f.Close()
	return shell.Write(f, changes)
}

func announce(c *provider.Ctx) {
	if os.Getenv("HAT_QUIET") == "1" {
		return
	}
	parts := []string{}
	for _, p := range provider.Enabled(c.Org) {
		parts = append(parts, p.Name())
	}
	fmt.Fprintf(os.Stderr, "%s %s %s\n", ui.Dim.Render("hat →"), ui.OrgStyle(c.Org).Render(c.Org.Name), ui.Dim.Render("("+strings.Join(parts, ", ")+")"))
}
