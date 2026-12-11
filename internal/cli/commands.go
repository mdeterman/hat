package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/mdeterman/hat/internal/config"
	"github.com/mdeterman/hat/internal/envx"
	"github.com/mdeterman/hat/internal/provider"
	"github.com/mdeterman/hat/internal/shell"
	"github.com/mdeterman/hat/internal/ui"
)

func (a *app) useCmd() *cobra.Command {
	return &cobra.Command{
		Use:               "use <org>",
		Short:             "Switch this shell to an org (same as `hat <org>`)",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: a.completeOrgs,
		RunE: func(_ *cobra.Command, args []string) error {
			cfg, err := a.load()
			if err != nil {
				return err
			}
			org, err := findOrg(cfg, args[0])
			if err != nil {
				return err
			}
			return a.activate(cfg, org)
		},
	}
}

func (a *app) offCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "off",
		Short: "Leave the org: restore the variables you had before hat",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if err := a.emit(envx.Plan(envx.Current(), nil, "")); err != nil {
				return err
			}
			fmt.Fprintln(os.Stderr, ui.Dim.Render("hat → off"))
			return nil
		},
	}
}

func (a *app) currentCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "current",
		Short: "Print the active org (empty when none)",
		Args:  cobra.NoArgs,
		Run: func(*cobra.Command, []string) {
			if o := os.Getenv(envx.OrgKey); o != "" {
				fmt.Println(o)
			}
		},
	}
}

func (a *app) promptCmd() *cobra.Command {
	var color bool
	cmd := &cobra.Command{
		Use:   "prompt",
		Short: "Print the active org for a shell prompt",
		Long: `Print the active org for a shell prompt. For speed in a prompt you can
also read $HAT_ORG directly, e.g. starship:

  [env_var.HAT_ORG]
  format = "[$env_value]($style) "`,
		Args: cobra.NoArgs,
		Run: func(*cobra.Command, []string) {
			name := os.Getenv(envx.OrgKey)
			if name == "" {
				return
			}
			if !color {
				fmt.Print(name)
				return
			}
			var org *config.Org
			if cfg, err := a.load(); err == nil {
				org = cfg.Find(name)
			}
			fmt.Print(ui.OrgStyle(org).Render(name))
		},
	}
	cmd.Flags().BoolVar(&color, "color", false, "color the name with the org's color")
	return cmd
}

func (a *app) listCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List orgs, their folders and the tools each switches",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			cfg, err := a.load()
			if err != nil {
				return err
			}
			cur := os.Getenv(envx.OrgKey)
			w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			for _, o := range cfg.Orgs {
				mark := " "
				if o.Name == cur {
					mark = "*"
				}
				var tools []string
				for _, p := range provider.Enabled(o) {
					tools = append(tools, p.Name())
				}
				fmt.Fprintf(w, "%s %s\t%s\t%s\t%s\n", mark, ui.OrgStyle(o).Render(o.Name), o.Description,
					strings.Join(tools, ","), ui.Dim.Render(strings.Join(o.Dirs, " ")))
			}
			return w.Flush()
		},
	}
}

func (a *app) doctorCmd() *cobra.Command {
	var online, all bool
	cmd := &cobra.Command{
		Use:   "doctor [org...]",
		Short: "Check every tool's login for the current hat (or each org)",
		Long: `Check every tool's login for the given orgs; with none, the hat you're in,
or every org when you're in none (--all for every org anyway). Exits 1 if
anything fails. --online also contacts clusters and clouds, which can be slow or open
a browser for exec-based kube logins.`,
		ValidArgsFunction: a.completeMoreOrgs,
		RunE: func(_ *cobra.Command, args []string) error {
			cfg, err := a.load()
			if err != nil {
				return err
			}
			if len(args) == 0 && !all {
				if cur := cfg.Find(os.Getenv(envx.OrgKey)); cur != nil {
					args = []string{cur.Name}
				}
			}
			orgs, err := pickOrgs(cfg, args)
			if err != nil {
				return err
			}
			type row struct {
				name string
				st   provider.Status
			}
			results := make([][]row, len(orgs))
			var wg sync.WaitGroup
			for i, o := range orgs {
				c := provider.NewCtx(cfg, o)
				c.Online = online
				prepErrs := c.Prepare()
				ps := provider.Enabled(o)
				results[i] = make([]row, len(ps))
				for j, p := range ps {
					wg.Add(1)
					go func() {
						defer wg.Done()
						ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
						defer cancel()
						st := p.Status(ctx, c)
						for _, e := range prepErrs {
							if strings.HasPrefix(e.Error(), p.Name()+":") && st.Level < provider.Fail {
								st = provider.Status{Level: provider.Fail, Summary: e.Error()}
							}
						}
						results[i][j] = row{p.Name(), st}
					}()
				}
			}
			wg.Wait()

			failed := false
			for i, o := range orgs {
				fmt.Println(ui.OrgStyle(o).Render(o.Name) + " " + ui.Dim.Render(o.Description))
				w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
				for _, r := range results[i] {
					icon := ui.Dim.Render("-")
					switch r.st.Level {
					case provider.OK:
						icon = ui.Green.Render("✓")
					case provider.Warn:
						icon = ui.Amber.Render("!")
					case provider.Fail:
						icon = ui.Red.Render("✗")
						failed = true
					}
					fmt.Fprintf(w, "  %s %s\t%s\n", icon, r.name, r.st.Summary)
				}
				if err := w.Flush(); err != nil {
					return err
				}
			}
			if failed {
				fmt.Println(ui.Dim.Render("\nfix with: hat login <org> [tool...]"))
				return exitError{1}
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&online, "online", false, "also check clusters and cloud tokens over the network")
	cmd.Flags().BoolVar(&all, "all", false, "check every org, not just the current hat")
	return cmd
}

// splitOrgArgs reads "[org] [tool...]": an org first if it names one,
// otherwise the hat this shell is in (nil if none).
func splitOrgArgs(cfg *config.Config, args []string) (*config.Org, []string) {
	if len(args) > 0 {
		if o := cfg.Find(args[0]); o != nil {
			return o, args[1:]
		}
	}
	if cur := os.Getenv(envx.OrgKey); cur != "" {
		if o := cfg.Find(cur); o != nil {
			return o, args
		}
	}
	return nil, args
}

func pickOrgs(cfg *config.Config, names []string) ([]*config.Org, error) {
	if len(names) == 0 {
		return cfg.Orgs, nil
	}
	var out []*config.Org
	for _, n := range names {
		o, err := findOrg(cfg, n)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, nil
}

func (a *app) loginCmd() *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:   "login [org] [tool...]",
		Short: "Log in to each of an org's tools that isn't logged in yet",
		Long: "Log in to each of an org's tools that isn't logged in yet, in that org's\n" +
			"folders. Leave out the org to use the hat you're in (hat login claude).\n" +
			"Tools: " + strings.Join(provider.Names(), ", ") + ".",
		ValidArgsFunction: func(cmd *cobra.Command, args []string, s string) ([]string, cobra.ShellCompDirective) {
			cfg, err := a.load()
			if err != nil {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			org, tools := splitOrgArgs(cfg, args)
			var out []string
			if org != nil {
				for _, p := range provider.Enabled(org) {
					if !containsFold(tools, p.Name()) {
						out = append(out, p.Name()+"\t"+org.Name)
					}
				}
			}
			if len(args) == 0 {
				orgs, _ := a.completeOrgs(cmd, args, s)
				out = append(out, orgs...)
			}
			return out, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(_ *cobra.Command, args []string) error {
			cfg, err := a.load()
			if err != nil {
				return err
			}
			org, tools := splitOrgArgs(cfg, args)
			if org == nil {
				if len(args) > 0 && provider.Get(args[0]) == nil {
					return fmt.Errorf("unknown org or tool %q (orgs: %s)", args[0], strings.Join(cfg.Names(), ", "))
				}
				return errors.New("not in a hat: use hat login <org> [tool...], or switch first")
			}
			args = append([]string{org.Name}, tools...)
			ps := provider.Enabled(org)
			if len(args) > 1 {
				ps = nil
				for _, n := range args[1:] {
					p := provider.Get(n)
					if p == nil {
						return fmt.Errorf("unknown org or tool %q (orgs: %s; tools: %s)", n, strings.Join(cfg.Names(), ", "), strings.Join(provider.Names(), ", "))
					}
					if !p.Enabled(org) {
						return fmt.Errorf("%s doesn't configure %s", org.Name, n)
					}
					ps = append(ps, p)
				}
			}
			c := provider.NewCtx(cfg, org)
			for _, err := range c.Prepare() {
				fmt.Fprintln(os.Stderr, ui.Amber.Render("warning:"), err)
			}
			ctx := context.Background()
			var failed []string
			for _, p := range ps {
				if !force {
					sctx, cancel := context.WithTimeout(ctx, 20*time.Second)
					st := p.Status(sctx, c)
					cancel()
					if st.Level == provider.OK {
						fmt.Fprintf(os.Stderr, "%s %s: %s\n", ui.Green.Render("✓"), p.Name(), st.Summary)
						continue
					}
				}
				fmt.Fprintf(os.Stderr, "%s %s\n", ui.Amber.Render("→"), p.Name())
				err := p.Login(ctx, c)
				switch {
				case errors.Is(err, provider.ErrNoLogin):
					fmt.Fprintf(os.Stderr, "  %s\n", ui.Dim.Render("nothing to log in to; check the config"))
				case err != nil:
					fmt.Fprintf(os.Stderr, "  %s %v\n", ui.Red.Render("✗"), err)
					failed = append(failed, p.Name())
				}
			}
			if len(failed) > 0 {
				return fmt.Errorf("login failed for %s", strings.Join(failed, ", "))
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "log in again even if already logged in")
	return cmd
}

func (a *app) kubeCmd() *cobra.Command {
	kube := &cobra.Command{Use: "kube", Short: "Manage the orgs' kubeconfigs"}
	kube.AddCommand(&cobra.Command{
		Use:   "sync [org...]",
		Short: "Copy each org's contexts from ~/.kube/config into its own kubeconfig",
		Long: `Copy each org's contexts (and their clusters and users) from the source
kubeconfig into the org's own file. Run it after adding a cluster with
az aks get-credentials / gcloud container clusters get-credentials outside
an org shell. The context you picked in the org is kept.`,
		ValidArgsFunction: a.completeMoreOrgs,
		RunE: func(_ *cobra.Command, args []string) error {
			cfg, err := a.load()
			if err != nil {
				return err
			}
			orgs, err := pickOrgs(cfg, args)
			if err != nil {
				return err
			}
			for _, o := range orgs {
				if o.Kube == nil {
					continue
				}
				res, err := provider.KubeSync(provider.NewCtx(cfg, o))
				if err != nil {
					return fmt.Errorf("%s: %w", o.Name, err)
				}
				fmt.Printf("%s  %s (current %s)\n", ui.OrgStyle(o).Render(o.Name), strings.Join(res.Contexts, ", "), res.Current)
				if len(res.Unmatched) > 0 {
					fmt.Printf("  %s no context matches %s\n", ui.Amber.Render("!"), strings.Join(res.Unmatched, ", "))
				}
			}
			return nil
		},
	})
	return kube
}

func (a *app) execCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "exec <org> -- <command> [args...]",
		Short: "Run one command in an org without switching this shell",
		Args:  cobra.MinimumNArgs(2),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, s string) ([]string, cobra.ShellCompDirective) {
			if len(args) == 0 {
				return a.completeOrgs(cmd, args, s)
			}
			return nil, cobra.ShellCompDirectiveDefault
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := a.load()
			if err != nil {
				return err
			}
			org, err := findOrg(cfg, args[0])
			if err != nil {
				return err
			}
			c := provider.NewCtx(cfg, org)
			for _, err := range c.Prepare() {
				fmt.Fprintln(os.Stderr, ui.Amber.Render("hat: warning:"), err)
			}
			run := exec.CommandContext(cmd.Context(), args[1], args[2:]...)
			run.Env = c.Environ()
			run.Stdin, run.Stdout, run.Stderr = os.Stdin, os.Stdout, os.Stderr
			err = run.Run()
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				return exitError{ee.ExitCode()}
			}
			return err
		},
	}
}

func (a *app) initCmd() *cobra.Command {
	return &cobra.Command{
		Use:       "init <shell>",
		Short:     "Print the shell hook: eval \"$(hat init zsh)\"",
		Args:      cobra.ExactArgs(1),
		ValidArgs: shell.Shells,
		RunE: func(_ *cobra.Command, args []string) error {
			code, err := shell.Init(args[0])
			if err != nil {
				return err
			}
			fmt.Print(code)
			return nil
		},
	}
}

func (a *app) configCmd() *cobra.Command {
	cfgCmd := &cobra.Command{Use: "config", Short: "Find, create or edit the config file"}
	path := func() string {
		if a.cfgPath != "" {
			return config.ExpandHome(a.cfgPath)
		}
		return config.DefaultPath()
	}
	var force bool
	initCmd := &cobra.Command{
		Use:   "init",
		Short: "Write a starter config",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			p := path()
			if _, err := os.Stat(p); err == nil && !force {
				return fmt.Errorf("%s already exists (--force to overwrite)", p)
			}
			if err := os.MkdirAll(dirOf(p), 0o700); err != nil {
				return err
			}
			if err := os.WriteFile(p, config.Template, 0o600); err != nil {
				return err
			}
			fmt.Println("wrote", p)
			return nil
		},
	}
	initCmd.Flags().BoolVar(&force, "force", false, "overwrite an existing config")
	cfgCmd.AddCommand(
		&cobra.Command{
			Use: "path", Short: "Print the config file's path", Args: cobra.NoArgs,
			Run: func(*cobra.Command, []string) { fmt.Println(path()) },
		},
		initCmd,
		&cobra.Command{
			Use: "edit", Short: "Open the config in $EDITOR, then check it", Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				editor := os.Getenv("EDITOR")
				if editor == "" {
					editor = "vi"
				}
				// $EDITOR may carry flags ("code -w"), so the shell splits it.
				ed := exec.CommandContext(cmd.Context(), "sh", "-c", editor+` "$1"`, "sh", path()) //nolint:gosec // runs the user's own $EDITOR
				ed.Stdin, ed.Stdout, ed.Stderr = os.Stdin, os.Stdout, os.Stderr
				if err := ed.Run(); err != nil {
					return err
				}
				if _, err := config.Load(path()); err != nil {
					return err
				}
				fmt.Println("config OK")
				return nil
			},
		},
	)
	return cfgCmd
}

func dirOf(p string) string {
	if i := strings.LastIndex(p, string(os.PathSeparator)); i > 0 {
		return p[:i]
	}
	return "."
}

// autoCmd is what the cd hook runs. It prints shell code on stdout, and
// only acts when the folder's org changes, so a manual `hat <org>`
// sticks until you cd into another org's folder.
func (a *app) autoCmd() *cobra.Command {
	var initial bool
	const dirOrgKey = "HAT_DIR_ORG"
	cmd := &cobra.Command{
		Use:    "__auto",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			cur := envx.Current()
			if cur["HAT_AUTO"] == "0" {
				return nil
			}
			cfg, err := a.load()
			if err != nil {
				if !errors.Is(err, config.ErrNoConfig) {
					fmt.Fprintln(os.Stderr, ui.Amber.Render("hat:"), err)
				}
				return nil // never break cd
			}
			dir := cur["PWD"]
			if dir == "" {
				dir, _ = os.Getwd()
			}
			m := cfg.Match(dir)
			mName := ""
			if m != nil {
				mName = m.Name
			}
			var changes []envx.Change
			var target *config.Org
			if mName != cur[dirOrgKey] {
				if mName == "" {
					changes = append(changes, envx.Change{Key: dirOrgKey, Unset: true})
				} else {
					changes = append(changes, envx.Change{Key: dirOrgKey, Value: mName})
				}
				if m != nil && m.Name != cur[envx.OrgKey] {
					target = m
				}
			}
			if initial && target == nil && m == nil && cur[envx.OrgKey] == "" && cfg.Default != "" {
				target = cfg.Find(cfg.Default)
			}
			if target != nil {
				c := provider.NewCtx(cfg, target)
				for _, err := range c.Prepare() {
					fmt.Fprintln(os.Stderr, ui.Amber.Render("hat: warning:"), err)
				}
				changes = append(changes, c.Changes()...)
				announce(c)
			}
			return shell.Write(os.Stdout, changes)
		},
	}
	cmd.Flags().BoolVar(&initial, "init", false, "first run in a new shell")
	return cmd
}
