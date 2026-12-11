package provider

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mdeterman/hat/internal/config"
)

func TestLinkShared(t *testing.T) {
	src, dir := t.TempDir(), filepath.Join(t.TempDir(), "codex")
	for _, f := range []string{"config.toml", "AGENTS.md"} {
		if err := os.WriteFile(filepath.Join(src, f), []byte(f), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	// The org's own AGENTS.md must survive.
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("own"), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 2 { // idempotent
		if err := linkShared(src, dir, []string{"config.toml", "AGENTS.md", "skills"}); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := os.Readlink(filepath.Join(dir, "config.toml")); got != filepath.Join(src, "config.toml") {
		t.Errorf("config.toml links to %q", got)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "AGENTS.md")); string(b) != "own" {
		t.Errorf("own AGENTS.md replaced: %q", b)
	}
	if _, err := os.Lstat(filepath.Join(dir, "skills")); err == nil {
		t.Error("linked an entry the source lacks")
	}
}

func TestAIHomeEnv(t *testing.T) {
	no := false
	cfg := &config.Config{StateDir: "/state"}
	for _, tc := range []struct {
		org  *config.Org
		p    Provider
		key  string
		want string
	}{
		{&config.Org{Name: "a", Codex: &config.AIHome{}}, codex{}, "CODEX_HOME", "/state/a/codex"},
		{&config.Org{Name: "a", Codex: &config.AIHome{Isolated: &no}}, codex{}, "CODEX_HOME", ""},
		{&config.Org{Name: "a", Gemini: &config.AIHome{}}, gemini{}, "GEMINI_CLI_HOME", "/state/a/gemini"},
		{&config.Org{Name: "a", Gemini: &config.AIHome{Isolated: &no}}, gemini{}, "GEMINI_CLI_HOME", ""},
	} {
		c := &Ctx{Cfg: cfg, Org: tc.org, Dir: cfg.OrgDir(tc.org)}
		env := tc.p.Env(c)
		if v, ok := env[tc.key]; !ok || v != tc.want {
			t.Errorf("%s isolated=%v: %s=%q, want %q", tc.p.Name(), tc.org, tc.key, v, tc.want)
		}
	}
}
