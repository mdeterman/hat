package provider

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/mdeterman/hat/internal/config"
)

// claude gives an org its own Claude Code login by pointing
// CLAUDE_CONFIG_DIR at a per-org folder. Settings, skills, plugins and the
// rest of ~/.claude are symlinked in, so only the login differs.
type claude struct{}

func (claude) Name() string               { return "claude" }
func (claude) Enabled(o *config.Org) bool { return o.Claude != nil }
func claudeDir(c *Ctx) string             { return filepath.Join(c.Dir, "claude") }

func (claude) Env(c *Ctx) map[string]string {
	if !c.Org.Claude.IsIsolated() {
		return map[string]string{"CLAUDE_CONFIG_DIR": ""}
	}
	return map[string]string{"CLAUDE_CONFIG_DIR": claudeDir(c)}
}

func (claude) Prepare(c *Ctx) error {
	cl := c.Org.Claude
	if !cl.IsIsolated() {
		return nil
	}
	// Link even when the instructions or settings fail, so Claude still
	// gets your global files.
	return errors.Join(
		writeInstructions(c, cl.SourceDir(), claudeDir(c), "CLAUDE.md"),
		writeSettings(cl.SourceDir(), claudeDir(c), cl.Settings),
		linkShared(cl.SourceDir(), claudeDir(c), cl.ShareList()),
	)
}

type claudeAuth struct {
	LoggedIn         bool   `json:"loggedIn"`
	AuthMethod       string `json:"authMethod"`
	Email            string `json:"email"`
	OrgName          string `json:"orgName"`
	SubscriptionType string `json:"subscriptionType"`
}

func (claude) Status(ctx context.Context, c *Ctx) Status {
	out, err := c.Output(ctx, "claude", "auth", "status", "--json")
	var a claudeAuth
	if jerr := json.Unmarshal([]byte(out), &a); jerr != nil {
		if err != nil {
			return fail("%s", firstLine(out+" "+err.Error()))
		}
		return fail("unreadable `claude auth status`")
	}
	if !a.LoggedIn {
		return fail("not logged in")
	}
	if a.Email == "" {
		// A token login (CLAUDE_CODE_OAUTH_TOKEN, setup-token, or a parent
		// Claude session) carries no account, so this folder has no login.
		return warn("no account login in this folder (auth: %s)", a.AuthMethod)
	}
	sum := a.Email
	if a.SubscriptionType != "" {
		sum += " (" + a.SubscriptionType + ")"
	}
	if a.OrgName != "" && !strings.Contains(a.OrgName, a.Email) {
		sum += " · " + a.OrgName
	}
	if want := c.Org.Claude.Email; want != "" && !strings.EqualFold(a.Email, want) {
		return warn("logged in as %s, expected %s", sum, want)
	}
	if !c.Org.Claude.IsIsolated() {
		sum += " · shared ~/.claude"
		if n := instructionsNote(c, false); n != "" {
			return warn("%s%s", sum, n)
		}
		if len(c.Org.Claude.Settings) > 0 {
			return warn("%s; settings not applied (shared folder, set isolated: true)", sum)
		}
	}
	if m, ok := c.Org.Claude.Settings["model"].(string); ok && m != "" {
		sum += " · model " + m
	}
	return ok("%s", sum)
}

func (claude) Login(ctx context.Context, c *Ctx) error {
	args := []string{"auth", "login"}
	if e := c.Org.Claude.Email; e != "" {
		args = append(args, "--email", e)
	}
	if c.Org.Claude.SSO {
		args = append(args, "--sso")
	}
	return c.Interactive(ctx, os.Stderr, "claude", args...)
}
