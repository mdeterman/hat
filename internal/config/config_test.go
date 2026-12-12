package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTemplateParses(t *testing.T) {
	cfg, err := Parse(Template)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Names(); len(got) != 2 || got[0] != "personal" || got[1] != "acme" {
		t.Fatalf("org order = %v", got)
	}
	// The starter config must not point at files `hat config init` doesn't
	// write: switching to an org would warn on every cd.
	for _, o := range cfg.Orgs {
		if o.Instructions != "" {
			t.Errorf("org %s: template sets instructions %q, a file that doesn't exist", o.Name, o.Instructions)
		}
	}
}

func TestParseRejectsUnknownFields(t *testing.T) {
	_, err := Parse([]byte("orgs:\n  a:\n    kube:\n      context: [x]\n"))
	if err == nil {
		t.Fatal("want error for misspelled field")
	}
}

func TestParseRejectsBadNames(t *testing.T) {
	for _, y := range []string{
		"orgs:\n  Bad Name:\n    color: red\n",
		"orgs:\n  a:\n    env:\n      1BAD: x\n",
		"default: nope\norgs:\n  a:\n    color: red\n",
		"orgs:\n  Acme:\n    color: red\n  acme:\n    color: blue\n",
	} {
		if _, err := Parse([]byte(y)); err == nil {
			t.Errorf("want error for %q", y)
		}
	}
}

func TestFindIgnoresCase(t *testing.T) {
	cfg, err := Parse([]byte("orgs:\n  BigCo360:\n    color: magenta\n"))
	if err != nil {
		t.Fatal(err)
	}
	if o := cfg.Find("bigco360"); o == nil || o.Name != "BigCo360" {
		t.Fatalf("Find = %v", o)
	}
}

func TestMatch(t *testing.T) {
	home, _ := os.UserHomeDir()
	cfg, err := Parse([]byte(`
orgs:
  acme:
    dirs: [~/github.com/Acme-*]
  ai:
    dirs: [~/github.com/Acme-AI/special]
  io:
    dirs: [~/gitlab.com/me]
`))
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"github.com/Acme-AI":           "acme",
		"github.com/Acme-AI/relay/src": "acme",
		"github.com/acme-hr/x":         "acme",
		"github.com/Acme-AI/special/x": "ai",
		"gitlab.com/me":                "io",
		"gitlab.com/me/tools/hat":      "io",
		"gitlab.com/me_other":          "",
		"github.com":                   "",
		"Downloads":                    "",
	}
	for rel, want := range cases {
		got := ""
		if o := cfg.Match(filepath.Join(home, rel)); o != nil {
			got = o.Name
		}
		if got != want {
			t.Errorf("Match(~/%s) = %q, want %q", rel, got, want)
		}
	}
}
