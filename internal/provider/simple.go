package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mdeterman/hat/internal/config"
)

// ---- gitlab -------------------------------------------------------------

// gitlab points glab at the org's host, and optionally its own config.
type gitlab struct{}

func (gitlab) Name() string               { return "gitlab" }
func (gitlab) Enabled(o *config.Org) bool { return o.GitLab != nil }

func (gitlab) Env(c *Ctx) map[string]string {
	env := map[string]string{"GITLAB_HOST": c.Org.GitLab.HostName()}
	if c.Org.GitLab.Isolated {
		env["GLAB_CONFIG_DIR"] = filepath.Join(c.Dir, "glab")
	}
	return env
}

func (gitlab) Prepare(c *Ctx) error {
	if c.Org.GitLab.Isolated {
		return os.MkdirAll(filepath.Join(c.Dir, "glab"), 0o700)
	}
	return nil
}

var glabUserRE = regexp.MustCompile(`(?i)logged in to \S+ as (\S+)`)

func (gitlab) Status(ctx context.Context, c *Ctx) Status {
	host := c.Org.GitLab.HostName()
	out, err := c.Output(ctx, "glab", "auth", "status", "--hostname", host)
	m := glabUserRE.FindStringSubmatch(out)
	if err != nil || m == nil {
		return fail("not logged in to %s", host)
	}
	if want := c.Org.GitLab.User; want != "" && m[1] != want {
		return warn("logged in as %s, expected %s", m[1], want)
	}
	return ok("%s on %s", m[1], host)
}

func (gitlab) Login(ctx context.Context, c *Ctx) error {
	return c.Interactive(ctx, os.Stderr, "glab", "auth", "login", "--hostname", c.Org.GitLab.HostName())
}

// ---- git ----------------------------------------------------------------

// git sets the commit identity and SSH key for the org's shells.
type git struct{}

func (git) Name() string               { return "git" }
func (git) Enabled(o *config.Org) bool { return o.Git != nil }

func (git) Env(c *Ctx) map[string]string {
	g, env := c.Org.Git, map[string]string{}
	if g.Name != "" {
		env["GIT_AUTHOR_NAME"], env["GIT_COMMITTER_NAME"] = g.Name, g.Name
	}
	if g.Email != "" {
		env["GIT_AUTHOR_EMAIL"], env["GIT_COMMITTER_EMAIL"] = g.Email, g.Email
	}
	if g.SSHKey != "" {
		env["GIT_SSH_COMMAND"] = fmt.Sprintf("ssh -i '%s' -o IdentitiesOnly=yes", config.ExpandHome(g.SSHKey))
	}
	return env
}

func (git) Prepare(*Ctx) error { return nil }

func (git) Status(_ context.Context, c *Ctx) Status {
	g := c.Org.Git
	if g.SSHKey != "" && !exists(config.ExpandHome(g.SSHKey)) {
		return fail("ssh key %s not found", g.SSHKey)
	}
	parts := []string{}
	if g.Name != "" || g.Email != "" {
		parts = append(parts, strings.TrimSpace(fmt.Sprintf("%s <%s>", g.Name, g.Email)))
	}
	if g.SSHKey != "" {
		parts = append(parts, "key "+g.SSHKey)
	}
	return ok("%s", strings.Join(parts, " · "))
}

func (git) Login(context.Context, *Ctx) error { return ErrNoLogin }

// ---- azure --------------------------------------------------------------

// azure checks the az login matches the org's tenant and subscription and
// can give the org its own AZURE_CONFIG_DIR. Without isolation the active
// subscription is global to az, so status warns when it differs.
type azure struct{}

func (azure) Name() string               { return "azure" }
func (azure) Enabled(o *config.Org) bool { return o.Azure != nil }

var guidRE = regexp.MustCompile(`^[0-9a-fA-F]{8}-([0-9a-fA-F]{4}-){3}[0-9a-fA-F]{12}$`)

func (azure) Env(c *Ctx) map[string]string {
	a, env := c.Org.Azure, map[string]string{}
	if a.Isolated {
		env["AZURE_CONFIG_DIR"] = filepath.Join(c.Dir, "azure")
	}
	if a.Tenant != "" {
		env["ARM_TENANT_ID"] = a.Tenant
	}
	if guidRE.MatchString(a.Subscription) {
		env["ARM_SUBSCRIPTION_ID"] = a.Subscription
	}
	return env
}

func (azure) Prepare(c *Ctx) error {
	if c.Org.Azure.Isolated {
		return os.MkdirAll(filepath.Join(c.Dir, "azure"), 0o700)
	}
	return nil
}

func (azure) Status(ctx context.Context, c *Ctx) Status {
	out, err := c.Output(ctx, "az", "account", "show", "-o", "json")
	var acct struct {
		Name     string `json:"name"`
		ID       string `json:"id"`
		TenantID string `json:"tenantId"`
		User     struct {
			Name string `json:"name"`
		} `json:"user"`
	}
	if err != nil || json.Unmarshal([]byte(out), &acct) != nil {
		return fail("not logged in")
	}
	a := c.Org.Azure
	sum := acct.User.Name + " · " + acct.Name
	if a.Tenant != "" && !strings.EqualFold(acct.TenantID, a.Tenant) {
		return warn("%s · active tenant %s, expected %s", sum, acct.TenantID, a.Tenant)
	}
	if s := a.Subscription; s != "" && s != acct.Name && !strings.EqualFold(s, acct.ID) {
		return warn("%s · expected subscription %q (az account set --subscription %q)", sum, s, s)
	}
	return ok("%s", sum)
}

func (azure) Login(ctx context.Context, c *Ctx) error {
	a := c.Org.Azure
	args := []string{"login"}
	if a.Tenant != "" {
		args = append(args, "--tenant", a.Tenant)
	}
	if err := c.Interactive(ctx, os.Stderr, "az", args...); err != nil {
		return err
	}
	if a.Subscription != "" {
		return c.Interactive(ctx, os.Stderr, "az", "account", "set", "--subscription", a.Subscription)
	}
	return nil
}

// ---- gcp ----------------------------------------------------------------

// gcp selects a gcloud named configuration (account + project) per shell.
type gcp struct{}

func (gcp) Name() string               { return "gcp" }
func (gcp) Enabled(o *config.Org) bool { return o.GCP != nil }

func (gcp) Env(c *Ctx) map[string]string {
	g, env := c.Org.GCP, map[string]string{}
	if g.Configuration != "" {
		env["CLOUDSDK_ACTIVE_CONFIG_NAME"] = g.Configuration
	}
	if g.Project != "" {
		env["CLOUDSDK_CORE_PROJECT"], env["GOOGLE_CLOUD_PROJECT"] = g.Project, g.Project
	}
	return env
}

func (gcp) Prepare(*Ctx) error { return nil }

func (gcp) Status(ctx context.Context, c *Ctx) Status {
	out, err := c.Output(ctx, "gcloud", "config", "list", "--format=json")
	var cfg struct {
		Core struct {
			Account string `json:"account"`
			Project string `json:"project"`
		} `json:"core"`
	}
	if err != nil || json.Unmarshal([]byte(out), &cfg) != nil {
		return fail("%s", firstLine(out))
	}
	if cfg.Core.Account == "" {
		return fail("no account in configuration %q", c.Org.GCP.Configuration)
	}
	sum := cfg.Core.Account + " · " + cfg.Core.Project
	if want := c.Org.GCP.Account; want != "" && cfg.Core.Account != want {
		return warn("%s · expected account %s", sum, want)
	}
	if c.Online {
		if _, err := c.Output(ctx, "gcloud", "auth", "print-access-token", "--quiet"); err != nil {
			return warn("%s · token expired (hat login %s gcp)", sum, c.Org.Name)
		}
	}
	return ok("%s", sum)
}

func (gcp) Login(ctx context.Context, c *Ctx) error {
	g := c.Org.GCP
	if g.Configuration != "" {
		if _, err := c.Output(ctx, "gcloud", "config", "configurations", "describe", g.Configuration); err != nil {
			if err := c.Interactive(ctx, os.Stderr, "gcloud", "config", "configurations", "create", g.Configuration, "--no-activate"); err != nil {
				return err
			}
		}
	}
	args := []string{"auth", "login"}
	if g.Account != "" {
		args = append(args, g.Account)
	}
	if err := c.Interactive(ctx, os.Stderr, "gcloud", args...); err != nil {
		return err
	}
	if g.Project != "" {
		return c.Interactive(ctx, os.Stderr, "gcloud", "config", "set", "project", g.Project)
	}
	return nil
}

// ---- aws ----------------------------------------------------------------

type aws struct{}

func (aws) Name() string               { return "aws" }
func (aws) Enabled(o *config.Org) bool { return o.AWS != nil }

func (aws) Env(c *Ctx) map[string]string {
	a, env := c.Org.AWS, map[string]string{}
	if a.Profile != "" {
		env["AWS_PROFILE"] = a.Profile
	}
	if a.Region != "" {
		env["AWS_REGION"], env["AWS_DEFAULT_REGION"] = a.Region, a.Region
	}
	return env
}

func (aws) Prepare(*Ctx) error { return nil }

func (aws) Status(ctx context.Context, c *Ctx) Status {
	p := c.Org.AWS.Profile
	if p != "" {
		out, err := c.Output(ctx, "aws", "configure", "list-profiles")
		if err != nil {
			return fail("%s", firstLine(out))
		}
		if !contains(strings.Fields(out), p) {
			return fail("profile %s not in ~/.aws/config", p)
		}
	}
	if !c.Online {
		return ok("profile %s", p)
	}
	out, err := c.Output(ctx, "aws", "sts", "get-caller-identity", "--query", "Arn", "--output", "text")
	if err != nil {
		return warn("profile %s · not logged in (hat login %s aws)", p, c.Org.Name)
	}
	return ok("%s", out)
}

func (aws) Login(ctx context.Context, c *Ctx) error {
	if c.Org.AWS.Profile == "" {
		return ErrNoLogin
	}
	return c.Interactive(ctx, os.Stderr, "aws", "sso", "login", "--profile", c.Org.AWS.Profile)
}

// ---- 1password ----------------------------------------------------------

type onePassword struct{}

func (onePassword) Name() string               { return "onepassword" }
func (onePassword) Enabled(o *config.Org) bool { return o.OnePassword != nil }

func (onePassword) Env(c *Ctx) map[string]string {
	return map[string]string{"OP_ACCOUNT": c.Org.OnePassword.Account}
}

func (onePassword) Prepare(*Ctx) error { return nil }

func (onePassword) Status(ctx context.Context, c *Ctx) Status {
	out, err := c.Output(ctx, "op", "account", "list", "--format=json")
	if err != nil {
		return fail("%s", firstLine(out))
	}
	var accts []map[string]any
	_ = json.Unmarshal([]byte(out), &accts)
	want := strings.ToLower(c.Org.OnePassword.Account)
	for _, a := range accts {
		for _, v := range a {
			if s, _ := v.(string); strings.ToLower(s) == want || strings.ToLower(strings.TrimSuffix(s, ".1password.com")) == want {
				return ok("%v", a["url"])
			}
		}
	}
	return fail("account %s not added to op (op account add)", c.Org.OnePassword.Account)
}

func (onePassword) Login(context.Context, *Ctx) error { return ErrNoLogin }

// ---- env ----------------------------------------------------------------

// envVars exports the org's plain env block. It is last, so it can
// override any provider's variable.
type envVars struct{}

func (envVars) Name() string               { return "env" }
func (envVars) Enabled(o *config.Org) bool { return len(o.Env) > 0 }

func (envVars) Env(c *Ctx) map[string]string {
	out := make(map[string]string, len(c.Org.Env))
	for k, v := range c.Org.Env {
		out[k] = config.ExpandHome(v)
	}
	return out
}

func (envVars) Prepare(*Ctx) error { return nil }

func (envVars) Status(_ context.Context, c *Ctx) Status {
	keys := make([]string, 0, len(c.Org.Env))
	for k := range c.Org.Env {
		keys = append(keys, k)
	}
	return ok("%d variables", len(keys))
}

func (envVars) Login(context.Context, *Ctx) error { return ErrNoLogin }

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
