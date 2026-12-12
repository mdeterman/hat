package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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

func TestGitHubTokenOverrideWarns(t *testing.T) {
	cfg := &config.Config{StateDir: t.TempDir()}
	org := &config.Org{Name: "a", GitHub: &config.GitHub{User: "me"}}
	c := &Ctx{Cfg: cfg, Org: org, Dir: cfg.OrgDir(org), Env: map[string]string{},
		Base: map[string]string{"GITHUB_TOKEN": "x", "PATH": os.Getenv("PATH")}}
	st := github{}.Status(t.Context(), c)
	if st.Level != Warn || !strings.Contains(st.Summary, "$GITHUB_TOKEN") {
		t.Fatalf("got %v %q, want a warning naming $GITHUB_TOKEN", st.Level, st.Summary)
	}
}

func TestWriteInstructions(t *testing.T) {
	root := t.TempDir()
	src, dir := filepath.Join(root, "src"), filepath.Join(root, "org", "claude")
	write := func(p, s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(src, "CLAUDE.md"), "global rules")
	write(filepath.Join(root, "acme.md"), "acme rules")
	cfg := &config.Config{Path: filepath.Join(root, "config.yaml")}
	org := &config.Org{Name: "acme", Instructions: "acme.md"} // relative to the config
	c := &Ctx{Cfg: cfg, Org: org}
	target := filepath.Join(dir, "CLAUDE.md")

	// An existing link to the global file is replaced by the merged file.
	if err := linkShared(src, dir, []string{"CLAUDE.md"}); err != nil {
		t.Fatal(err)
	}
	if err := writeInstructions(c, src, dir, "CLAUDE.md"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(target)
	got := string(b)
	if !strings.HasPrefix(got, instructionsMarker) || !strings.Contains(got, "global rules\n\nacme rules") {
		t.Fatalf("merged file:\n%s", got)
	}
	if fi, _ := os.Lstat(target); fi.Mode()&os.ModeSymlink != 0 {
		t.Fatal("still a symlink")
	}

	// Without instructions, hat's copy goes and the link comes back.
	org.Instructions = ""
	if err := writeInstructions(c, src, dir, "CLAUDE.md"); err != nil {
		t.Fatal(err)
	}
	if err := linkShared(src, dir, []string{"CLAUDE.md"}); err != nil {
		t.Fatal(err)
	}
	if l, _ := os.Readlink(target); l != filepath.Join(src, "CLAUDE.md") {
		t.Fatalf("link not restored: %q", l)
	}

	// A file you wrote yourself is never replaced.
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	write(target, "mine")
	org.Instructions = "acme.md"
	if err := writeInstructions(c, src, dir, "CLAUDE.md"); err == nil {
		t.Fatal("replaced the user's own file without an error")
	}
	if b, _ := os.ReadFile(target); string(b) != "mine" {
		t.Fatalf("own file changed: %q", b)
	}
}

func TestWriteSettings(t *testing.T) {
	root := t.TempDir()
	src, dir := filepath.Join(root, "src"), filepath.Join(root, "claude")
	if err := os.MkdirAll(src, 0o700); err != nil {
		t.Fatal(err)
	}
	global := `{"model":"opus","theme":"dark","env":{"A":"1"},"hooks":{"Stop":[{"x":1}]}}`
	if err := os.WriteFile(filepath.Join(src, "settings.json"), []byte(global), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := linkShared(src, dir, []string{"settings.json"}); err != nil {
		t.Fatal(err)
	}
	over := map[string]any{"model": "sonnet", "effortLevel": "medium", "env": map[string]any{"B": "2"},
		"hooks": map[string]any{"Stop": []any{map[string]any{"x": 1}, map[string]any{"y": 2}}}}
	if err := writeSettings(src, dir, over); err != nil {
		t.Fatal(err)
	}
	read := func() map[string]any {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, "settings.json"))
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]any{}
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	m := read()
	env, _ := m["env"].(map[string]any)
	stop, _ := m["hooks"].(map[string]any)["Stop"].([]any)
	if m["model"] != "sonnet" || m["effortLevel"] != "medium" || m["theme"] != "dark" || env["A"] != "1" || env["B"] != "2" || len(stop) != 2 {
		t.Fatalf("merged: %v", m)
	}

	// What Claude saves in between survives until an input changes.
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"model":"opus"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeSettings(src, dir, over); err != nil {
		t.Fatal(err)
	}
	if read()["model"] != "opus" {
		t.Fatal("rewrote settings.json though nothing changed")
	}

	// No overrides: hat's file goes, and the link comes back.
	if err := writeSettings(src, dir, nil); err != nil {
		t.Fatal(err)
	}
	if err := linkShared(src, dir, []string{"settings.json"}); err != nil {
		t.Fatal(err)
	}
	if l, _ := os.Readlink(filepath.Join(dir, "settings.json")); l != filepath.Join(src, "settings.json") {
		t.Fatalf("link not restored: %q", l)
	}
}

func TestMissingInstructionsStillLinks(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src")
	if err := os.MkdirAll(src, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "CLAUDE.md"), []byte("global"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{Path: filepath.Join(root, "config.yaml"), StateDir: filepath.Join(root, "state")}
	org := &config.Org{Name: "acme", Instructions: "missing.md", Claude: &config.Claude{Source: src, Share: []string{"CLAUDE.md"}}}
	c := &Ctx{Cfg: cfg, Org: org, Dir: cfg.OrgDir(org)}
	if err := (claude{}).Prepare(c); err == nil {
		t.Fatal("want an error naming the missing instructions file")
	}
	if l, _ := os.Readlink(filepath.Join(claudeDir(c), "CLAUDE.md")); l != filepath.Join(src, "CLAUDE.md") {
		t.Fatalf("global CLAUDE.md not linked as a fallback: %q", l)
	}
}
