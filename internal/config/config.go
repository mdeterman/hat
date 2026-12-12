// Package config loads hat's YAML config: the orgs, the folders that
// select each one, and the per-tool settings each provider reads.
package config

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

//go:embed template.yaml
var Template []byte

// Config is the whole config file.
type Config struct {
	// StateDir holds each org's isolated tool folders
	// (<state_dir>/<org>/{claude,gh,kubeconfig,...}).
	StateDir string `yaml:"state_dir,omitempty"`
	// Default is the org a new shell starts in when its folder maps to none.
	Default string `yaml:"default,omitempty"`
	// Orgs in file order.
	Orgs []*Org `yaml:"-"`

	OrgMap map[string]*Org `yaml:"orgs"`
	Path   string          `yaml:"-"`
}

// Org is one context to switch into.
type Org struct {
	Name        string            `yaml:"-"`
	Description string            `yaml:"description,omitempty"`
	Color       string            `yaml:"color,omitempty"`
	Dirs        []string          `yaml:"dirs,omitempty"`
	Env         map[string]string `yaml:"env,omitempty"`
	// Instructions is a Markdown file of org-only rules for AI tools. hat
	// appends it to your global CLAUDE.md / AGENTS.md / GEMINI.md in the
	// org's isolated folders. Relative paths start at the config's folder.
	Instructions string `yaml:"instructions,omitempty"`

	Claude      *Claude      `yaml:"claude,omitempty"`
	Codex       *AIHome      `yaml:"codex,omitempty"`
	Gemini      *AIHome      `yaml:"gemini,omitempty"`
	Kube        *Kube        `yaml:"kube,omitempty"`
	GitHub      *GitHub      `yaml:"github,omitempty"`
	GitLab      *GitLab      `yaml:"gitlab,omitempty"`
	Git         *Git         `yaml:"git,omitempty"`
	Azure       *Azure       `yaml:"azure,omitempty"`
	GCP         *GCP         `yaml:"gcp,omitempty"`
	AWS         *AWS         `yaml:"aws,omitempty"`
	OnePassword *OnePassword `yaml:"onepassword,omitempty"`
}

// Claude selects the Claude Code login (subscription) for the org.
type Claude struct {
	// Isolated gives the org its own CLAUDE_CONFIG_DIR, and so its own login.
	// Default true. false uses your normal ~/.claude login.
	Isolated *bool  `yaml:"isolated,omitempty"`
	Email    string `yaml:"email,omitempty"`
	SSO      bool   `yaml:"sso,omitempty"`
	// Share lists entries of Source symlinked into the isolated folder, so
	// settings, skills and plugins follow you. Default: DefaultClaudeShare.
	Share  []string `yaml:"share,omitempty"`
	Source string   `yaml:"source,omitempty"`
	// Settings are merged over your settings.json for this org only, the
	// way Claude Code merges scopes: e.g. {model: sonnet} or extra hooks.
	// Needs isolated.
	Settings map[string]any `yaml:"settings,omitempty"`
}

// DefaultClaudeShare is what an isolated Claude folder links back to ~/.claude.
var DefaultClaudeShare = []string{
	"CLAUDE.md", "settings.json", "keybindings.json",
	"agents", "commands", "hooks", "skills", "plugins", "projects",
}

func (c *Claude) IsIsolated() bool { return c.Isolated == nil || *c.Isolated }

func (c *Claude) ShareList() []string {
	if c.Share != nil {
		return c.Share
	}
	return DefaultClaudeShare
}

func (c *Claude) SourceDir() string {
	if c.Source != "" {
		return ExpandHome(c.Source)
	}
	return ExpandHome("~/.claude")
}

// AIHome gives an AI CLI that keeps its login in a home folder (Codex,
// Gemini) its own folder per org, with your settings linked back in.
type AIHome struct {
	// Isolated gives the org its own folder, and so its own login.
	// Default true. false uses your normal one.
	Isolated *bool    `yaml:"isolated,omitempty"`
	Share    []string `yaml:"share,omitempty"`
	Source   string   `yaml:"source,omitempty"`
}

// DefaultCodexShare is what an isolated Codex home links back to ~/.codex.
// Sessions and history stay per org.
var DefaultCodexShare = []string{
	"config.toml", "AGENTS.md", "hooks.json", "rules", "skills", "plugins", "prompts",
}

// DefaultGeminiShare is what an isolated Gemini home links back to ~/.gemini.
var DefaultGeminiShare = []string{
	"settings.json", "GEMINI.md", "commands", "extensions", "trustedFolders.json",
}

func (a *AIHome) IsIsolated() bool { return a.Isolated == nil || *a.Isolated }

// ShareList is Share, or def when unset.
func (a *AIHome) ShareList(def []string) []string {
	if a.Share != nil {
		return a.Share
	}
	return def
}

// SourceDir is Source, or def when unset.
func (a *AIHome) SourceDir(def string) string { return ExpandHome(or(a.Source, def)) }

// Kube picks contexts out of a source kubeconfig into the org's own file.
type Kube struct {
	Contexts []string `yaml:"contexts"` // names or globs
	Default  string   `yaml:"default,omitempty"`
	Source   string   `yaml:"source,omitempty"` // default ~/.kube/config
}

func (k *Kube) SourcePath() string {
	if k.Source != "" {
		return ExpandHome(k.Source)
	}
	return ExpandHome("~/.kube/config")
}

type GitHub struct {
	User string `yaml:"user,omitempty"`
	Host string `yaml:"host,omitempty"` // default github.com
}

func (g *GitHub) HostName() string { return or(g.Host, "github.com") }

type GitLab struct {
	User string `yaml:"user,omitempty"`
	Host string `yaml:"host,omitempty"` // default gitlab.com
	// Isolated gives glab its own GLAB_CONFIG_DIR for this org.
	Isolated bool `yaml:"isolated,omitempty"`
}

func (g *GitLab) HostName() string { return or(g.Host, "gitlab.com") }

type Git struct {
	Name   string `yaml:"name,omitempty"`
	Email  string `yaml:"email,omitempty"`
	SSHKey string `yaml:"ssh_key,omitempty"`
}

type Azure struct {
	Tenant       string `yaml:"tenant,omitempty"`
	Subscription string `yaml:"subscription,omitempty"` // name or id
	// Isolated gives az its own AZURE_CONFIG_DIR (its own login) for this org.
	Isolated bool `yaml:"isolated,omitempty"`
}

type GCP struct {
	Configuration string `yaml:"configuration,omitempty"` // gcloud named configuration
	Account       string `yaml:"account,omitempty"`
	Project       string `yaml:"project,omitempty"`
}

type AWS struct {
	Profile string `yaml:"profile,omitempty"`
	Region  string `yaml:"region,omitempty"`
}

type OnePassword struct {
	Account string `yaml:"account"` // shorthand, sign-in address, email or uuid
}

var (
	nameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)
	envRE  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// DefaultPath is $HAT_CONFIG, else $XDG_CONFIG_HOME/hat/config.yaml.
func DefaultPath() string {
	if p := os.Getenv("HAT_CONFIG"); p != "" {
		return ExpandHome(p)
	}
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		base = ExpandHome("~/.config")
	}
	return filepath.Join(base, "hat", "config.yaml")
}

// ErrNoConfig is returned by Load when the file does not exist.
var ErrNoConfig = errors.New("no config file")

// Load reads and validates the config at path ("" for DefaultPath).
func Load(path string) (*Config, error) {
	if path == "" {
		path = DefaultPath()
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w at %s (run: hat config init)", ErrNoConfig, path)
	}
	if err != nil {
		return nil, err
	}
	cfg, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	cfg.Path = path
	return cfg, nil
}

// Parse decodes and validates config YAML.
func Parse(data []byte) (*Config, error) {
	cfg := &Config{}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(cfg); err != nil {
		return nil, err
	}
	// A second pass over the raw nodes recovers the orgs' file order.
	var raw struct {
		Orgs yaml.Node `yaml:"orgs"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	for i := 0; i+1 < len(raw.Orgs.Content); i += 2 {
		name := raw.Orgs.Content[i].Value
		org := cfg.OrgMap[name]
		if org == nil {
			return nil, fmt.Errorf("org %q has no settings", name)
		}
		org.Name = name
		cfg.Orgs = append(cfg.Orgs, org)
	}
	return cfg, cfg.validate()
}

func (c *Config) validate() error {
	if len(c.Orgs) == 0 {
		return errors.New("no orgs defined")
	}
	seen := map[string]bool{}
	for _, o := range c.Orgs {
		if seen[strings.ToLower(o.Name)] {
			return fmt.Errorf("org %q is defined twice (names ignore case)", o.Name)
		}
		seen[strings.ToLower(o.Name)] = true
		if !nameRE.MatchString(o.Name) {
			return fmt.Errorf("org name %q: use letters, digits, - and _", o.Name)
		}
		for k := range o.Env {
			if !envRE.MatchString(k) {
				return fmt.Errorf("org %s: env name %q is not a valid variable name", o.Name, k)
			}
		}
		if o.Kube != nil && len(o.Kube.Contexts) == 0 {
			return fmt.Errorf("org %s: kube.contexts is empty", o.Name)
		}
		if o.OnePassword != nil && o.OnePassword.Account == "" {
			return fmt.Errorf("org %s: onepassword.account is empty", o.Name)
		}
	}
	if c.Default != "" && c.Find(c.Default) == nil {
		return fmt.Errorf("default org %q is not defined", c.Default)
	}
	return nil
}

// Find returns the org with that name (any case), or nil.
func (c *Config) Find(name string) *Org {
	for _, o := range c.Orgs {
		if strings.EqualFold(o.Name, name) {
			return o
		}
	}
	return nil
}

// Names lists the orgs in file order.
func (c *Config) Names() []string {
	out := make([]string, len(c.Orgs))
	for i, o := range c.Orgs {
		out[i] = o.Name
	}
	return out
}

// StateRoot is where per-org tool folders live.
func (c *Config) StateRoot() string {
	if c.StateDir != "" {
		return ExpandHome(c.StateDir)
	}
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		base = ExpandHome("~/.local/share")
	}
	return filepath.Join(base, "hat")
}

// InstructionsPath is the org's instructions file, or "" if it has none.
func (c *Config) InstructionsPath(o *Org) string {
	if o.Instructions == "" {
		return ""
	}
	p := ExpandHome(o.Instructions)
	if !filepath.IsAbs(p) && c.Path != "" {
		p = filepath.Join(filepath.Dir(c.Path), p)
	}
	return p
}

// OrgDir is the org's own state folder.
func (c *Config) OrgDir(o *Org) string { return filepath.Join(c.StateRoot(), o.Name) }

// ExpandHome turns a leading ~ into the home directory.
func ExpandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err == nil {
			return filepath.Join(home, p[1:])
		}
	}
	return p
}

func or(v, def string) string {
	if v != "" {
		return v
	}
	return def
}
