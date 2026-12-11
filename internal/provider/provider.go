// Package provider holds one provider per tool hat switches: each says
// which environment variables select the org's account, prepares the org's
// own folders, reports whether you're logged in, and runs the login.
package provider

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/mdeterman/hat/internal/config"
	"github.com/mdeterman/hat/internal/envx"
)

// Level grades a Status.
type Level int

const (
	Skip Level = iota
	OK
	Warn
	Fail
)

// Status is one provider's health for one org.
type Status struct {
	Level   Level
	Summary string
}

func ok(f string, a ...any) Status   { return Status{OK, fmt.Sprintf(f, a...)} }
func warn(f string, a ...any) Status { return Status{Warn, fmt.Sprintf(f, a...)} }
func fail(f string, a ...any) Status { return Status{Fail, fmt.Sprintf(f, a...)} }

// ErrNoLogin is returned by providers that have nothing to log in to.
var ErrNoLogin = errors.New("nothing to log in to")

// Provider is one switchable tool.
type Provider interface {
	Name() string
	Enabled(o *config.Org) bool
	// Env returns the variables that select the org. "" means "your own
	// value": hat restores what you had before it, or unsets it.
	Env(c *Ctx) map[string]string
	// Prepare creates the org's folders and files. Runs on every switch,
	// so it must be quick, quiet and idempotent.
	Prepare(c *Ctx) error
	Status(ctx context.Context, c *Ctx) Status
	Login(ctx context.Context, c *Ctx) error
}

// All providers, in the order they are shown.
var All = []Provider{claude{}, codex{}, gemini{}, kube{}, github{}, gitlab{}, git{}, azure{}, gcp{}, aws{}, onePassword{}, envVars{}}

// Get returns the provider with that name, or nil.
func Get(name string) Provider {
	for _, p := range All {
		if p.Name() == name {
			return p
		}
	}
	return nil
}

// Names lists every provider name.
func Names() []string {
	out := make([]string, len(All))
	for i, p := range All {
		out[i] = p.Name()
	}
	return out
}

// Enabled lists the providers the org configures.
func Enabled(o *config.Org) []Provider {
	var out []Provider
	for _, p := range All {
		if p.Enabled(o) {
			out = append(out, p)
		}
	}
	return out
}

// Ctx is one org's view: its config, state folder and target environment.
type Ctx struct {
	Cfg    *config.Config
	Org    *config.Org
	Dir    string            // the org's state folder
	Env    map[string]string // target environment ("" = your own value)
	Online bool              // let Status reach the network
	// Base is the environment hat was started with.
	Base map[string]string
}

// NewCtx builds the org's context and target environment.
func NewCtx(cfg *config.Config, org *config.Org) *Ctx {
	c := &Ctx{Cfg: cfg, Org: org, Dir: cfg.OrgDir(org), Env: map[string]string{}, Base: envx.Current()}
	for _, p := range Enabled(org) {
		for k, v := range p.Env(c) {
			c.Env[k] = v
		}
	}
	// For the prompt: hat_prompt_info reads these.
	var tools []string
	for _, p := range Enabled(org) {
		tools = append(tools, p.Name())
	}
	c.Env["HAT_TOOLS"] = strings.Join(tools, ",")
	if org.Color != "" {
		c.Env["HAT_COLOR"] = org.Color
	}
	return c
}

// Changes are what the shell must do to enter this org.
func (c *Ctx) Changes() []envx.Change { return envx.Plan(c.Base, c.Env, c.Org.Name) }

// Environ is the org's full environment, for child processes.
func (c *Ctx) Environ() []string { return envx.FromMap(envx.Apply(c.Base, c.Changes())) }

// Original is the user's own value of key, from before hat managed it.
func (c *Ctx) Original(key string) (string, bool) { return envx.Original(c.Base, key) }

// Prepare runs every enabled provider's Prepare.
func (c *Ctx) Prepare() []error {
	if err := os.MkdirAll(c.Dir, 0o700); err != nil {
		return []error{err}
	}
	var errs []error
	for _, p := range Enabled(c.Org) {
		if err := p.Prepare(c); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", p.Name(), err))
		}
	}
	return errs
}

// Command builds a command that runs in the org's environment.
func (c *Ctx) Command(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = c.Environ()
	return cmd
}

// Output runs a command in the org's environment and returns its trimmed
// combined output.
func (c *Ctx) Output(ctx context.Context, name string, args ...string) (string, error) {
	if _, err := exec.LookPath(name); err != nil {
		return "", fmt.Errorf("%s is not installed", name)
	}
	out, err := c.Command(ctx, name, args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// Interactive runs a command attached to the terminal, in the org's
// environment, echoing it first.
func (c *Ctx) Interactive(ctx context.Context, w io.Writer, name string, args ...string) error {
	fmt.Fprintf(w, "  $ %s %s\n", name, strings.Join(args, " "))
	cmd := c.Command(ctx, name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return s
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
