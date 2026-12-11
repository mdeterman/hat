package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/mdeterman/hat/internal/config"
)

// linkShared symlinks each named entry of src into dir, skipping entries
// src lacks and ones dir already has (linked, or the org's own copy).
func linkShared(src, dir string, names []string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	for _, name := range names {
		from, to := filepath.Join(src, name), filepath.Join(dir, name)
		if !exists(from) {
			continue
		}
		if _, err := os.Lstat(to); err == nil {
			continue
		}
		if err := os.Symlink(from, to); err != nil {
			return err
		}
	}
	return nil
}

// ---- codex --------------------------------------------------------------

// codex gives an org its own Codex CLI login by pointing CODEX_HOME at a
// per-org folder, with config, AGENTS.md, skills and the like linked from
// ~/.codex.
type codex struct{}

func (codex) Name() string               { return "codex" }
func (codex) Enabled(o *config.Org) bool { return o.Codex != nil }
func codexDir(c *Ctx) string             { return filepath.Join(c.Dir, "codex") }

func (codex) Env(c *Ctx) map[string]string {
	if !c.Org.Codex.IsIsolated() {
		return map[string]string{"CODEX_HOME": ""}
	}
	return map[string]string{"CODEX_HOME": codexDir(c)}
}

func (codex) Prepare(c *Ctx) error {
	a := c.Org.Codex
	if !a.IsIsolated() {
		return nil
	}
	return linkShared(a.SourceDir("~/.codex"), codexDir(c), a.ShareList(config.DefaultCodexShare))
}

func (codex) Status(ctx context.Context, c *Ctx) Status {
	out, err := c.Output(ctx, "codex", "login", "status")
	line := firstLine(out)
	if err != nil || !strings.HasPrefix(strings.ToLower(line), "logged in") {
		if strings.Contains(line, "not installed") || line == "" {
			return fail("%s", firstLine(out+" "+errString(err)))
		}
		return fail("not logged in")
	}
	sum := "ChatGPT"
	if strings.Contains(strings.ToLower(line), "api key") {
		sum = "API key" // the status line shows part of the key: keep it out
	}
	if !c.Org.Codex.IsIsolated() {
		sum += " · shared ~/.codex"
	}
	return ok("%s", sum)
}

func (codex) Login(ctx context.Context, c *Ctx) error {
	return c.Interactive(ctx, os.Stderr, "codex", "login")
}

// ---- gemini -------------------------------------------------------------

// gemini gives an org its own Gemini CLI login by pointing GEMINI_CLI_HOME
// (the folder that holds .gemini) at a per-org folder.
type gemini struct{}

func (gemini) Name() string               { return "gemini" }
func (gemini) Enabled(o *config.Org) bool { return o.Gemini != nil }
func geminiHome(c *Ctx) string            { return filepath.Join(c.Dir, "gemini") }

// geminiDir is the .gemini folder the CLI reads for this org.
func geminiDir(c *Ctx) string {
	if c.Org.Gemini.IsIsolated() {
		return filepath.Join(geminiHome(c), ".gemini")
	}
	if h := c.Base["GEMINI_CLI_HOME"]; h != "" {
		return filepath.Join(h, ".gemini")
	}
	return config.ExpandHome("~/.gemini")
}

func (gemini) Env(c *Ctx) map[string]string {
	if !c.Org.Gemini.IsIsolated() {
		return map[string]string{"GEMINI_CLI_HOME": ""}
	}
	return map[string]string{"GEMINI_CLI_HOME": geminiHome(c)}
}

func (gemini) Prepare(c *Ctx) error {
	a := c.Org.Gemini
	if !a.IsIsolated() {
		return nil
	}
	return linkShared(a.SourceDir("~/.gemini"), geminiDir(c), a.ShareList(config.DefaultGeminiShare))
}

func (gemini) Status(_ context.Context, c *Ctx) Status {
	if _, err := exec.LookPath("gemini"); err != nil {
		return warn("gemini is not installed")
	}
	shared := ""
	if !c.Org.Gemini.IsIsolated() {
		shared = " · shared ~/.gemini"
	}
	env := orgEnv(c)
	for _, k := range []string{"GEMINI_API_KEY", "GOOGLE_API_KEY"} {
		if env[k] != "" {
			return ok("API key ($%s)%s", k, shared)
		}
	}
	dir := geminiDir(c)
	if !exists(filepath.Join(dir, "oauth_creds.json")) {
		return fail("not logged in")
	}
	var acct struct {
		Active string `json:"active"`
	}
	if data, err := os.ReadFile(filepath.Join(dir, "google_accounts.json")); err == nil {
		_ = json.Unmarshal(data, &acct)
	}
	if acct.Active == "" {
		return ok("Google login%s", shared)
	}
	return ok("%s%s", acct.Active, shared)
}

// Login has no command of its own in the Gemini CLI: it signs in on first
// run, so start it and let it ask.
func (gemini) Login(ctx context.Context, c *Ctx) error {
	fmt.Fprintln(os.Stderr, "  Gemini signs in on first run: pick \"Login with Google\", then /quit.")
	return c.Interactive(ctx, os.Stderr, "gemini")
}

// orgEnv is the org's full environment as a map.
func orgEnv(c *Ctx) map[string]string {
	m := map[string]string{}
	for _, kv := range c.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			m[k] = v
		}
	}
	return m
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
