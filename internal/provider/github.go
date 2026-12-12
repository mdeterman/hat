package provider

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"gopkg.in/yaml.v3"

	"github.com/mdeterman/hat/internal/config"
)

// github gives an org its own GH_CONFIG_DIR whose active account is the
// org's user. gh keeps tokens in the keyring per user, so an account you
// already logged in to is reused without logging in again. git pushes
// through `gh auth git-credential` follow the same account.
type github struct{}

func (github) Name() string               { return "github" }
func (github) Enabled(o *config.Org) bool { return o.GitHub != nil }
func ghDir(c *Ctx) string                 { return filepath.Join(c.Dir, "gh") }

func (github) Env(c *Ctx) map[string]string {
	env := map[string]string{"GH_CONFIG_DIR": ghDir(c)}
	if h := c.Org.GitHub.HostName(); h != "github.com" {
		env["GH_HOST"] = h
	}
	return env
}

// globalGHDir is the gh config folder you use outside hat.
func globalGHDir(c *Ctx) string {
	if v, ok := c.Original("GH_CONFIG_DIR"); ok && v != "" {
		return v
	}
	if x, ok := c.Original("XDG_CONFIG_HOME"); ok && x != "" {
		return filepath.Join(x, "gh")
	}
	return config.ExpandHome("~/.config/gh")
}

type ghHost struct {
	GitProtocol string         `yaml:"git_protocol"`
	Users       map[string]any `yaml:"users"`
}

func (github) Prepare(c *Ctx) error {
	dir := ghDir(c)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	global := globalGHDir(c)
	if cfg := filepath.Join(global, "config.yml"); exists(cfg) {
		if to := filepath.Join(dir, "config.yml"); !exists(to) {
			if err := os.Symlink(cfg, to); err != nil {
				return err
			}
		}
	}
	hosts := filepath.Join(dir, "hosts.yml")
	user := c.Org.GitHub.User
	if exists(hosts) || user == "" {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(global, "hosts.yml"))
	if err != nil {
		return nil //nolint:nilerr // nothing to reuse: `hat login` will do it
	}
	var all map[string]ghHost
	if err := yaml.Unmarshal(data, &all); err != nil {
		return nil //nolint:nilerr // unreadable: `hat login` will do it
	}
	host := c.Org.GitHub.HostName()
	h, found := all[host]
	if _, known := h.Users[user]; !found || !known {
		return nil
	}
	proto := h.GitProtocol
	if proto == "" {
		proto = "https"
	}
	// Same shape gh writes; the token stays in the keyring under the user.
	body := fmt.Sprintf("%s:\n    git_protocol: %s\n    users:\n        %s:\n    user: %s\n", host, proto, user, user)
	return os.WriteFile(hosts, []byte(body), 0o600)
}

var ghAccountRE = regexp.MustCompile(`account (\S+)`)

// ghTokenVars are the variables gh reads a token from for host, in its
// order of precedence. A token there beats every account in hosts.yml.
func ghTokenVars(host string) []string {
	if host == "github.com" {
		return []string{"GH_TOKEN", "GITHUB_TOKEN"}
	}
	return []string{"GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN"}
}

func (github) Status(ctx context.Context, c *Ctx) Status {
	host := c.Org.GitHub.HostName()
	env := orgEnv(c)
	for _, k := range ghTokenVars(host) {
		if env[k] == "" {
			continue
		}
		if _, fromHat := c.Env[k]; fromHat {
			break // the org's env: block sets it on purpose
		}
		return warn("$%s is set in this shell, so gh and git use that token, not the org's account (unset %s)", k, k)
	}
	out, err := c.Output(ctx, "gh", "auth", "status", "--hostname", host, "--active")
	m := ghAccountRE.FindStringSubmatch(out)
	if err != nil || m == nil {
		return fail("not logged in to %s", host)
	}
	if want := c.Org.GitHub.User; want != "" && m[1] != want {
		return warn("active account %s, expected %s", m[1], want)
	}
	return ok("%s on %s", m[1], host)
}

func (github) Login(ctx context.Context, c *Ctx) error {
	host := c.Org.GitHub.HostName()
	if err := c.Interactive(ctx, os.Stderr, "gh", "auth", "login", "--hostname", host, "--git-protocol", "https", "--web"); err != nil {
		return err
	}
	if u := c.Org.GitHub.User; u != "" {
		_ = c.Command(ctx, "gh", "auth", "switch", "--hostname", host, "--user", u).Run()
	}
	return nil
}
