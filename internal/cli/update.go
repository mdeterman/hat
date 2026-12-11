package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/mdeterman/hat/internal/ui"
	"github.com/mdeterman/hat/internal/update"
)

func (a *app) updateCmd() *cobra.Command {
	var check, force bool
	var want string
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Update hat to the latest GitHub release",
		Long: `Download the latest release (or --version) for this platform from GitHub,
verify it against the release's checksums.txt, and replace this binary.

A public repo needs no login. For a private one hat uses $HAT_GITHUB_TOKEN,
$GITHUB_TOKEN or $GH_TOKEN, or else your gh login (the repo owner's
account if you have it, whichever gh account is active).`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			exe, err := update.Executable()
			if err != nil {
				return err
			}
			if pm := update.PackageManager(exe); pm != "" && !check {
				return fmt.Errorf("%s is managed by a package manager; run: %s", exe, pm)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			src := update.DefaultSource()
			var rel *update.Release
			if want != "" {
				rel, err = src.Tag(ctx, want)
			} else {
				rel, err = src.Latest(ctx)
			}
			if err != nil {
				return err
			}
			cur := a.version
			newer := update.Newer(cur, rel.TagName)
			if check {
				switch {
				case newer:
					fmt.Printf("hat %s → %s available: hat update\n", cur, rel.TagName)
				case !update.IsRelease(cur):
					fmt.Printf("hat %s (dev build); latest release %s: hat update --force\n", cur, rel.TagName)
				default:
					fmt.Printf("hat %s is up to date\n", cur)
				}
				return nil
			}
			if !newer && want == "" && !force {
				if !update.IsRelease(cur) {
					return errors.New("this is a dev build (" + cur + "); `hat update --force` installs release " + rel.TagName)
				}
				fmt.Printf("hat %s is up to date\n", cur)
				return nil
			}
			fmt.Fprintf(os.Stderr, "%s downloading %s…\n", ui.Dim.Render("hat"), rel.TagName)
			bin, err := src.Download(ctx, rel)
			if err != nil {
				return err
			}
			if err := update.Replace(exe, bin); err != nil {
				return err
			}
			fmt.Printf("%s hat %s → %s (%s)\n", ui.Green.Render("✓"), cur, rel.TagName, exe)
			return nil
		},
	}
	cmd.Flags().BoolVar(&check, "check", false, "only report whether an update is available")
	cmd.Flags().BoolVar(&force, "force", false, "reinstall even if up to date (or replace a dev build)")
	cmd.Flags().StringVar(&want, "version", "", "install this release tag instead of the latest, e.g. v0.2.0")
	return cmd
}
